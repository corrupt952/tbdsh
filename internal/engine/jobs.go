package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
)

type jobState int

const (
	jobRunning jobState = iota
	jobStopped
	jobDone
)

func (st jobState) String() string {
	return [...]string{"Running", "Stopped", "Done"}[st]
}

type job struct {
	id       int
	pid      int
	cmd      string
	state    jobState
	exitCode int
	changed  chan struct{}
	process  jobProcess
	cancel   context.CancelFunc
	killedBy syscall.Signal
}

type jobTable struct {
	jobs           []*job
	lastJobID      int
	lastBGPID      int
	lastShellJobID int
}

func (t *jobTable) lastBackgroundJob() (string, bool) {
	switch {
	case t.lastShellJobID > 0:
		return fmt.Sprintf("%%%d", t.lastShellJobID), true
	case t.lastBGPID > 0:
		return strconv.Itoa(t.lastBGPID), true
	}
	return "", false
}

func (s *Session) addJob(j *job) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastJobID++
	j.id = s.lastJobID
	j.changed = make(chan struct{})
	s.jobs = append(s.jobs, j)
	return j
}

func (s *Session) setJobState(j *job, state jobState, exitCode int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.state == jobDone {
		return
	}
	j.state, j.exitCode = state, exitCode
	close(j.changed)
	j.changed = make(chan struct{})
}

func (s *Session) awaitJob(ctx context.Context, j *job) (jobState, int, error) {
	for {
		s.mu.Lock()
		state, exitCode, changed := j.state, j.exitCode, j.changed
		s.mu.Unlock()
		if state != jobRunning {
			return state, exitCode, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return state, exitInterrupted, ctx.Err()
		}
	}
}

func (s *Session) startBackground(ctx context.Context, run *pipelineRun, std stdio) outcome {
	_, isFile := std.in.(*os.File)
	sharesInput := std.in == s.opts.Stdin
	if sharesInput && !isFile {
		std.in = bytes.NewReader(nil)
	}
	child := s.subshell(std)
	if !run.negated && child.leadingProcesses(ctx, run.stages, stageInput{}, std.err) == len(run.stages) {
		commands, err := child.resolveProcesses(ctx, run.stages)
		if err == nil {
			err = s.startProcessJob(ctx, commands, std)
		}
		return outcome{code: errCode(err), printed: true, err: err}
	}
	if sharesInput {
		std.in = bytes.NewReader(nil)
		child.opts.Stdin = std.in
	}
	s.startShellJob(child, run, std)
	return outcome{printed: true}
}

func (s *Session) startShellJob(child *Session, run *pipelineRun, std stdio) {
	ctx, cancel := context.WithCancel(context.Background())
	j := s.addJob(&job{cmd: run.text(), cancel: cancel})
	s.mu.Lock()
	s.lastShellJobID = j.id
	s.mu.Unlock()
	release := holdOutputs(std.out, std.err)
	go func() {
		defer release()
		defer cancel()
		res := child.runPipeline(ctx, run, std)
		if ctx.Err() == nil {
			child.finishStatement(res, std)
		}
		child.finishShellJobs(ctx)
		s.setJobState(j, jobDone, s.shellJobExitCode(j, res.code))
	}()
}

func (s *Session) shellJobExitCode(j *job, exitCode int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.killedBy != 0 {
		return exitSignalBase + int(j.killedBy)
	}
	return exitCode
}

func (s *Session) finishShellJobs(ctx context.Context) {
	s.mu.Lock()
	jobs := append([]*job(nil), s.jobs...)
	s.mu.Unlock()
	for _, j := range jobs {
		if j.cancel == nil {
			continue
		}
		if _, _, err := s.awaitJob(ctx, j); err != nil {
			j.cancel()
		}
	}
}

func (s *Session) findJob(spec string) (*job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if spec == "" {
		for i := len(s.jobs) - 1; i >= 0; i-- {
			if s.jobs[i].state != jobDone {
				return s.jobs[i], nil
			}
		}
		return nil, errors.New("no current job")
	}
	id, err := strconv.Atoi(strings.TrimPrefix(spec, "%"))
	if err != nil {
		return nil, fmt.Errorf("invalid job spec %q", spec)
	}
	for _, j := range s.jobs {
		if j.id == id {
			return j, nil
		}
	}
	return nil, fmt.Errorf("job %%%d not found", id)
}

func (s *Session) builtinJobs(stdout io.Writer) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var remaining []*job
	for _, j := range s.jobs {
		pid := "-"
		if j.pid > 0 {
			pid = strconv.Itoa(j.pid)
		}
		fmt.Fprintf(stdout, "[%d] %-8s %s\t%s\n", j.id, j.state, pid, j.cmd)
		if j.state != jobDone {
			remaining = append(remaining, j)
		}
	}
	s.jobs = remaining
	return 0
}

func (s *Session) builtinWait(ctx context.Context, args []string, stderr io.Writer) int {
	if len(args) == 0 {
		s.mu.Lock()
		jobs := append([]*job(nil), s.jobs...)
		s.mu.Unlock()
		last := 0
		for _, j := range jobs {
			last = s.waitForJob(ctx, j, stderr)
		}
		return last
	}
	last := 0
	for _, target := range args {
		j, pid, err := s.waitTarget(target)
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "wait: %v\n", err)
			last = 1
		case j != nil:
			last = s.waitForJob(ctx, j, stderr)
		default:
			last = waitForChild(ctx, pid)
		}
	}
	return last
}

func (s *Session) waitTarget(target string) (j *job, pid int, err error) {
	if strings.HasPrefix(target, "%") {
		j, err = s.findJob(target)
		return j, 0, err
	}
	if pid, err = strconv.Atoi(target); err != nil {
		return nil, 0, fmt.Errorf("invalid pid %q", target)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.pid == pid {
			return j, pid, nil
		}
	}
	return nil, pid, nil
}

func (s *Session) waitForJob(ctx context.Context, j *job, stderr io.Writer) int {
	state, exitCode, _ := s.awaitJob(ctx, j)
	if state == jobStopped {
		fmt.Fprintf(stderr, "wait: job [%d] is stopped and was not waited for\t%s\n", j.id, j.cmd)
	}
	return exitCode
}

type killRequest struct {
	signal  syscall.Signal
	targets []string
}

func parseKillArgs(args []string) (killRequest, error) {
	if len(args) == 0 || len(args[0]) < 2 || args[0][0] != '-' {
		return killRequest{signal: syscall.SIGTERM, targets: args}, nil
	}
	signal, err := parseSignal(args[0][1:])
	if err != nil {
		return killRequest{}, &unsupportedUsageError{message: err.Error()}
	}
	return killRequest{signal: signal, targets: args[1:]}, nil
}

func (s *Session) builtinKill(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "kill: usage: kill [-SIG] <pid|%id>")
		return 1
	}
	req, err := parseKillArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "kill: %v\n", err)
		return 1
	}
	if len(req.targets) == 0 {
		fmt.Fprintln(stderr, "kill: missing target pid or %job")
		return 1
	}
	exitCode := 0
	for _, target := range req.targets {
		if err := s.signalTarget(target, req.signal); err != nil {
			fmt.Fprintf(stderr, "kill: %v\n", err)
			exitCode = 1
		}
	}
	return exitCode
}

func (s *Session) signalTarget(target string, signal syscall.Signal) error {
	if !strings.HasPrefix(target, "%") {
		pid, err := strconv.Atoi(target)
		if err != nil {
			return fmt.Errorf("invalid pid %q", target)
		}
		return signalPID(pid, signal)
	}
	j, err := s.findJob(target)
	if err != nil {
		return err
	}
	if j.cancel == nil {
		return j.process.signal(signal)
	}
	return s.signalShellJob(j, signal)
}

func (s *Session) signalShellJob(j *job, signal syscall.Signal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.state == jobDone {
		return fmt.Errorf("job %%%d has already finished", j.id)
	}
	switch signal {
	case 0:
		return nil
	case syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGKILL, syscall.SIGTERM:
		j.killedBy = signal
		j.cancel()
		return nil
	}
	return fmt.Errorf("job %%%d runs inside the shell and only accepts HUP, INT, QUIT, KILL and TERM", j.id)
}

func parseSignal(name string) (syscall.Signal, error) {
	if n, err := strconv.Atoi(name); err == nil {
		return syscall.Signal(n), nil
	}
	if signal, ok := signalsByName[strings.TrimPrefix(strings.ToUpper(name), "SIG")]; ok {
		return signal, nil
	}
	return 0, fmt.Errorf("unknown signal %q", name)
}

func (s *Session) builtinDisown(args []string, stderr io.Writer) int {
	if s.isReadOnly() {
		fmt.Fprintln(stderr, "disown: blocked in read-only sandbox")
		return 1
	}
	if len(args) == 0 {
		args = []string{""}
	}
	if args[0] == "-a" {
		s.mu.Lock()
		jobs := append([]*job(nil), s.jobs...)
		s.mu.Unlock()
		for _, j := range jobs {
			s.forgetJob(j, stderr)
		}
		return 0
	}
	exitCode := 0
	for _, spec := range args {
		j, err := s.findJob(spec)
		if err != nil {
			fmt.Fprintf(stderr, "disown: %v\n", err)
			exitCode = 1
			continue
		}
		s.forgetJob(j, stderr)
	}
	return exitCode
}

func (s *Session) forgetJob(j *job, stderr io.Writer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.state == jobStopped {
		fmt.Fprintf(stderr, "disown: warning: stopped job [%d] (%d) will not receive SIGHUP/SIGCONT\n", j.id, j.pid)
	}
	if j.cancel != nil && j.state == jobRunning {
		fmt.Fprintf(stderr, "disown: warning: job [%d] runs inside the shell and ends when the shell exits\n", j.id)
	}
	var remaining []*job
	for _, other := range s.jobs {
		if other != j {
			remaining = append(remaining, other)
		}
	}
	s.jobs = remaining
}
