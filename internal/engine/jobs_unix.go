//go:build unix

package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/corrupt952/tbdsh/internal/sys"
)

type jobProcess struct {
	group *processGroup
	ttyFD int
}

var signalsByName = map[string]syscall.Signal{
	"HUP":  unix.SIGHUP,
	"INT":  unix.SIGINT,
	"QUIT": unix.SIGQUIT,
	"KILL": unix.SIGKILL,
	"TERM": unix.SIGTERM,
	"STOP": unix.SIGSTOP,
	"CONT": unix.SIGCONT,
	"USR1": unix.SIGUSR1,
	"USR2": unix.SIGUSR2,
}

func (p jobProcess) signal(signal syscall.Signal) error {
	return sys.SendSignal(p.group.id(), signal)
}

func signalPID(pid int, signal syscall.Signal) error {
	return syscall.Kill(pid, signal)
}

func waitForChild(ctx context.Context, pid int) int {
	exitCode := make(chan int, 1)
	go func() {
		res, err := sys.WaitProcStatus(pid, 0)
		if err != nil {
			exitCode <- 0
			return
		}
		exitCode <- exitCodeOf(res)
	}()
	select {
	case code := <-exitCode:
		return code
	case <-ctx.Done():
		return exitInterrupted
	}
}

func resolveTTYFD(std stdio) int {
	for _, stream := range []any{std.in, std.out, std.err, os.Stdin} {
		f, ok := stream.(*os.File)
		if !ok {
			continue
		}
		if _, err := unix.IoctlGetInt(int(f.Fd()), unix.TIOCGPGRP); err == nil {
			return int(f.Fd())
		}
	}
	return -1
}

func (s *Session) reapJob(j *job, stderr io.Writer) {
	for {
		res, err := sys.WaitProcStatus(j.pid, unix.WUNTRACED|unix.WCONTINUED)
		switch {
		case err == nil && res.Stopped:
			s.setJobState(j, jobStopped, exitSignalBase+int(res.StopSig))
		case err == nil && res.Continued:
			s.setJobState(j, jobRunning, 0)
		default:
			group := j.process.group
			releaseErr := group.release()
			code, err := group.result(res)
			if res.Signaled && res.Signal != unix.SIGPIPE {
				code, err = exitCodeOf(res), nil
			}
			finished := outcome{code: code, err: err}.withError(releaseErr)
			s.finishStatement(finished, stdio{err: stderr})
			s.setJobState(j, jobDone, finished.code)
			return
		}
	}
}

func (s *Session) processJob(args []string) (*job, error) {
	spec := ""
	if len(args) > 0 {
		spec = args[0]
	}
	j, err := s.findJob(spec)
	if err != nil {
		return nil, err
	}
	if j.cancel != nil {
		return nil, fmt.Errorf("job %%%d runs inside the shell; use 'wait %%%d' to wait for it", j.id, j.id)
	}
	return j, nil
}

func (s *Session) builtinFg(args []string, stdout, stderr io.Writer) int {
	j, err := s.processJob(args)
	if err != nil {
		fmt.Fprintf(stderr, "fg: %v\n", err)
		return 1
	}
	s.mu.Lock()
	state, exitCode := j.state, j.exitCode
	s.mu.Unlock()
	if state == jobDone {
		return exitCode
	}
	if s.opts.Interactive {
		ttyFD := j.process.ttyFD
		if ttyFD < 0 {
			ttyFD = 0
		}
		_ = sys.GiveTerminal(ttyFD, j.process.group.id())
		defer func() { _ = sys.GiveTerminal(ttyFD, unix.Getpgrp()) }()
	}
	s.setJobState(j, jobRunning, 0)
	_ = j.process.signal(unix.SIGCONT)
	state, exitCode, _ = s.awaitJob(context.Background(), j)
	if state == jobStopped {
		fmt.Fprintf(stderr, "\n[%d] Stopped\t%s\n", j.id, j.cmd)
	}
	return exitCode
}

func (s *Session) builtinBg(args []string, stderr io.Writer) int {
	j, err := s.processJob(args)
	if err == nil {
		s.setJobState(j, jobRunning, 0)
		err = j.process.signal(unix.SIGCONT)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bg: %v\n", err)
		return 1
	}
	return 0
}
