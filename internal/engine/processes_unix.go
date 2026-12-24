//go:build unix

package engine

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/corrupt952/tbdsh/internal/sys"
	"github.com/corrupt952/tbdsh/internal/table"
)

const canRunProcessGroups = true

type processGroup struct {
	handles    []*sys.ProcHandle
	streams    *childStreams
	redirected []*redirection
	filters    sync.WaitGroup
	lastFilter *builtinResult
	released   chan struct{}
}

func (s *Session) startProcesses(ctx context.Context, commands []externalCommand, std stdio, foreground bool) (*processGroup, int, error) {
	streams, err := openChildStreams(std)
	if err != nil {
		return nil, 1, err
	}
	group := &processGroup{streams: streams, released: make(chan struct{})}
	var upstream *os.File
	for i, command := range commands {
		stageStd := streams.stdio
		if upstream != nil {
			stageStd.in = upstream
		}
		var downstream, output *os.File
		code := 1
		isLast := i == len(commands)-1
		if !isLast || len(command.filters) > 0 {
			if downstream, output, err = os.Pipe(); err == nil {
				stageStd.out = output
			}
		}
		if err == nil {
			code, err = s.startProcess(ctx, group, command, stageStd, foreground && i == 0)
		}
		closeFiles(upstream, output)
		if err == nil && len(command.filters) > 0 {
			code = 1
			downstream, err = s.startFilters(ctx, group, command.filters, downstream, std, isLast)
		}
		if err != nil {
			closeFiles(downstream)
			group.kill(unix.SIGTERM)
			group.reapAll()
			group.restoreTerminal()
			_ = group.release()
			return nil, code, err
		}
		upstream = downstream
	}
	streams.closeChildEnds()
	return group, 0, nil
}

func (s *Session) startProcess(ctx context.Context, group *processGroup, command externalCommand, std stdio, foreground bool) (int, error) {
	redirected, err := s.openRedirects(ctx, command.redirects, std, nil)
	if err != nil {
		return 1, err
	}
	group.redirected = append(group.redirected, redirected)
	handle, err := sys.StartProc(sys.ProcSpec{
		Path:          command.path,
		Args:          command.args,
		Dir:           s.Cwd(),
		Env:           command.env,
		Stdin:         redirected.in,
		Stdout:        redirected.out,
		Stderr:        redirected.err,
		ForegroundTTY: foreground,
		Pgid:          group.id(),
	})
	if err != nil {
		return exitCommandNotFound, err
	}
	group.handles = append(group.handles, handle)
	return 0, nil
}

func (g *processGroup) id() int {
	if len(g.handles) == 0 {
		return 0
	}
	return g.handles[0].PGID
}

func (g *processGroup) last() *sys.ProcHandle {
	return g.handles[len(g.handles)-1]
}

func (g *processGroup) kill(signal unix.Signal) {
	if g.id() > 0 {
		_ = unix.Kill(-g.id(), signal)
	}
}

func (g *processGroup) reapAll() {
	for _, handle := range g.handles {
		reapProcess(handle.PID)
	}
}

func (g *processGroup) release() error {
	g.streams.closeChildEnds()
	g.streams.copies.Wait()
	g.filters.Wait()
	close(g.released)
	var firstErr error
	for _, redirected := range g.redirected {
		if err := redirected.close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (g *processGroup) restoreTerminal() {
	if len(g.handles) > 0 {
		_ = g.handles[0].RestoreTerminal()
	}
}

func (g *processGroup) interruptOnCancel(ctx context.Context) (stop func()) {
	finished := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			g.kill(unix.SIGINT)
		case <-finished:
			return
		}
		select {
		case <-time.After(150 * time.Millisecond):
			g.kill(unix.SIGKILL)
		case <-finished:
		}
	}()
	return func() { close(finished) }
}

func (g *processGroup) waitUntilExitOrStop() (sys.ProcWaitResult, error) {
	results := make([]sys.ProcWaitResult, len(g.handles))
	errs := make([]error, len(g.handles))
	var wg sync.WaitGroup
	wg.Add(len(g.handles))
	for i := range g.handles {
		go func(i int) {
			defer wg.Done()
			for {
				results[i], errs[i] = sys.WaitProcStatus(g.handles[i].PID, unix.WUNTRACED|unix.WCONTINUED)
				if errs[i] != nil || !results[i].Continued {
					return
				}
			}
		}(i)
	}
	wg.Wait()
	last := len(results) - 1
	for i, handle := range g.handles[:last] {
		if results[i].Stopped {
			go reapProcess(handle.PID)
		}
	}
	return results[last], errs[last]
}

func reapProcess(pid int) {
	_, _ = sys.WaitProcStatus(pid, 0)
}

func exitCodeOf(res sys.ProcWaitResult) int {
	if res.Signaled {
		return exitSignalBase + int(res.Signal)
	}
	return res.ExitCode
}

func (s *Session) runProcesses(ctx context.Context, commands []externalCommand, std stdio, foreground bool) (int, error) {
	group, code, err := s.startProcesses(ctx, commands, std, foreground && s.opts.Interactive)
	if err != nil {
		return code, err
	}
	stopInterrupting := group.interruptOnCancel(ctx)
	res, err := group.waitUntilExitOrStop()
	stopInterrupting()
	group.restoreTerminal()
	if err == nil && res.Stopped {
		return s.suspend(group, commands, std, res), nil
	}
	if releaseErr := group.release(); err == nil {
		err = releaseErr
	}
	if err != nil {
		return 1, err
	}
	if foreground && s.opts.Interactive && res.Signaled && res.Signal == unix.SIGINT {
		s.interruptScript()
		return exitInterrupted, nil
	}
	code, err = group.result(res)
	if ctx.Err() != nil && (code == 0 || group.lastFilter != nil) {
		return exitInterrupted, nil
	}
	return code, err
}

func (g *processGroup) result(res sys.ProcWaitResult) (int, error) {
	if g.lastFilter == nil {
		return exitCodeOf(res), nil
	}
	return g.lastFilter.code, g.lastFilter.err
}

func (s *Session) suspend(group *processGroup, commands []externalCommand, std stdio, res sys.ProcWaitResult) int {
	ttyFD := -1
	if s.opts.Interactive {
		ttyFD = resolveTTYFD(std)
	}
	code := exitSignalBase + int(res.StopSig)
	j := s.addJob(&job{
		pid:      group.last().PID,
		cmd:      commandTexts(commands),
		state:    jobStopped,
		exitCode: code,
		process:  jobProcess{group: group, ttyFD: ttyFD},
	})
	go s.reapJob(j, std.err)
	fmt.Fprintf(std.err, "\n[%d] Stopped\t%s\n", j.id, j.cmd)
	return code
}

func commandTexts(commands []externalCommand) string {
	var parts []string
	for _, command := range commands {
		parts = append(parts, command.text)
	}
	return strings.Join(parts, " | ")
}

func (s *Session) startProcessJob(ctx context.Context, commands []externalCommand, std stdio) error {
	group, _, err := s.startProcesses(ctx, commands, std, false)
	if err != nil {
		return err
	}
	pid := group.last().PID
	j := s.addJob(&job{pid: pid, cmd: commandTexts(commands), process: jobProcess{group: group, ttyFD: -1}})
	s.mu.Lock()
	s.lastBGPID, s.lastShellJobID = pid, 0
	s.mu.Unlock()
	for _, handle := range group.handles[:len(group.handles)-1] {
		go reapProcess(handle.PID)
	}
	release := holdOutputs(std.out, std.err)
	go func() {
		defer release()
		s.reapJob(j, std.err)
	}()
	return nil
}

func (s *Session) readFirstLines(ctx context.Context, commands []externalCommand, std stdio, limit int) (*table.Table, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	std.out = write
	group, _, err := s.startProcesses(ctx, commands, std, false)
	if err != nil {
		closeFiles(read, write)
		return nil, err
	}
	group.closeAfterFilters(write)
	stopInterrupting := group.interruptOnCancel(ctx)
	lines := readLines(read, limit)
	closeFiles(read)
	group.endAfterClosedPipe()
	stopInterrupting()
	return lines, group.release()
}

func readLines(r io.Reader, limit int) *table.Table {
	lines := table.New()
	lines.AddCol("line", table.ColStr)
	buffered := bufio.NewReaderSize(r, 32<<10)
	for i := 0; i < limit; i++ {
		line, err := buffered.ReadString('\n')
		if line != "" {
			lines.Cols[0].PushString(strings.TrimRight(line, "\r\n"))
		}
		if err != nil {
			break
		}
	}
	return lines
}

func (g *processGroup) endAfterClosedPipe() {
	exited := make(chan struct{})
	go func() {
		g.reapAll()
		close(exited)
	}()
	g.signalUntil(exited)
	<-exited
}
