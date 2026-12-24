package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/corrupt952/tbdsh/internal/engine"
)

const (
	interactiveMaxRows  = 200
	exitCodeInterrupted = 130
)

type shell struct {
	options
	stdin          io.Reader
	stdout, stderr io.Writer
	color          bool
	session        *engine.Session
}

func newShell(o options, stdin io.Reader, stdout, stderr io.Writer) *shell {
	sh := &shell{options: o, stdin: stdin, stdout: stdout, stderr: stderr, color: isTerminal(stdout)}
	interactive := !o.commandSet && len(o.script) == 0 && isTerminal(stdin)
	if !o.maxRowsSet {
		sh.maxRows = 0
		if interactive {
			sh.maxRows = interactiveMaxRows
		}
	}
	sh.session = engine.NewSession(engine.Options{
		Stdin:       stdin,
		Stdout:      stdout,
		Stderr:      stderr,
		Interactive: interactive && sh.color,
		Format:      o.format,
		RawUnits:    o.rawUnits,
		MaxRows:     sh.maxRows,
		Arg0:        o.progName,
		DescribeCommand: func(src string) string {
			return redactSecrets(strings.TrimSpace(src))
		},
	})
	return sh
}

func (sh *shell) run() int {
	defer sh.session.Close()
	ctx := context.Background()
	switch {
	case sh.commandSet:
		return sh.runSource(ctx, sh.command)
	case len(sh.script) > 0:
		return sh.runScript(ctx, sh.script[0], sh.script[1:])
	case !isTerminal(sh.stdin):
		return sh.runPipedInput(ctx)
	}
	return sh.runInteractive(ctx)
}

func (sh *shell) runScript(ctx context.Context, path string, args []string) int {
	src, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(sh.stderr, "tbdsh: %s: %v\n", path, err)
		return 1
	}
	sh.session.SetArg0(path)
	sh.session.SetPosArgs(args)
	return sh.runSource(ctx, string(src))
}

func (sh *shell) runPipedInput(ctx context.Context) int {
	src, err := io.ReadAll(sh.stdin)
	if err != nil {
		fmt.Fprintf(sh.stderr, "tbdsh: read stdin: %v\n", err)
		return 1
	}
	return sh.runSource(ctx, string(src))
}

func (sh *shell) runSource(ctx context.Context, src string) int {
	res := sh.execute(ctx, src)
	sh.session.RunOnExitHooks(ctx)
	if requested, code := sh.session.IsExitRequested(); requested {
		return code
	}
	return res.ExitCode
}

func (sh *shell) execute(ctx context.Context, src string) engine.Result {
	res := sh.executeWithoutStats(ctx, src)
	if sh.showStats {
		fmt.Fprintf(sh.stderr, "[rows=%d elapsed=%s]\n", res.Rows, res.Elapsed.Round(time.Microsecond))
	}
	return res
}

func (sh *shell) executeWithoutStats(ctx context.Context, src string) engine.Result {
	res := sh.session.Exec(ctx, src)
	switch {
	case errors.Is(res.Err, context.Canceled):
		if res.ExitCode == 0 {
			res.ExitCode = exitCodeInterrupted
		}
	case res.Err != nil:
		fmt.Fprintf(sh.stderr, "tbdsh: %v\n", res.Err)
	case res.Table != nil && !res.Printed:
		if err := res.Table.PrintFormatted(sh.stdout, sh.maxRows, sh.format, sh.color, sh.rawUnits); err != nil {
			fmt.Fprintf(sh.stderr, "tbdsh: %v\n", err)
			if res.ExitCode == 0 {
				res.ExitCode = 1
			}
		}
	}
	return res
}

func isTerminal(stream interface{}) bool {
	f, ok := stream.(*os.File)
	return ok && f != nil && term.IsTerminal(int(f.Fd()))
}
