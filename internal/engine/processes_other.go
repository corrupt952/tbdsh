//go:build !unix

package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"

	"github.com/corrupt952/tbdsh/internal/table"
)

const canRunProcessGroups = false

var errProcessGroupsUnsupported = errors.New("process groups are not supported on this platform")

func (s *Session) runProcesses(ctx context.Context, commands []externalCommand, std stdio, _ bool) (int, error) {
	if len(commands) != 1 {
		return 1, errProcessGroupsUnsupported
	}
	cmd := exec.CommandContext(ctx, commands[0].path, commands[0].args[1:]...)
	cmd.Dir = s.Cwd()
	cmd.Env = commands[0].env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = std.in, std.out, std.err
	if err := cmd.Start(); err != nil {
		return exitCommandNotFound, err
	}
	err := cmd.Wait()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return errCode(err), err
}

func (s *Session) readFirstLines(context.Context, []externalCommand, stdio, int) (*table.Table, error) {
	return nil, errProcessGroupsUnsupported
}

func (s *Session) startProducer(context.Context, []externalCommand, stdio) (rowProducer, error) {
	return nil, errProcessGroupsUnsupported
}

func (s *Session) startProcessJob(context.Context, []externalCommand, stdio) error {
	return errProcessGroupsUnsupported
}

type jobProcess struct{}

func (jobProcess) signal(syscall.Signal) error {
	return errProcessGroupsUnsupported
}

var signalsByName = map[string]syscall.Signal{
	"HUP":  syscall.SIGHUP,
	"INT":  syscall.SIGINT,
	"QUIT": syscall.SIGQUIT,
	"KILL": syscall.SIGKILL,
	"TERM": syscall.SIGTERM,
}

func signalPID(pid int, _ syscall.Signal) error {
	return fmt.Errorf("process %d: only %%job targets are supported on this platform", pid)
}

func waitForChild(context.Context, int) int {
	return 0
}

func (s *Session) builtinFg(_ []string, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "fg: not supported on this platform")
	return 1
}

func (s *Session) builtinBg(_ []string, stderr io.Writer) int {
	fmt.Fprintln(stderr, "bg: not supported on this platform")
	return 1
}
