package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/corrupt952/tbdsh/internal/repl"
	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	gitStatusTimeout   = 500 * time.Millisecond
	continuationPrompt = "... "
)

type interactiveShell struct {
	*shell
	editor     *repl.Editor
	pending    strings.Builder
	continuing atomic.Bool
	last       commandSummary
}

type commandSummary struct {
	elapsed    time.Duration
	rows, cols int
}

func (sh *shell) runInteractive(ctx context.Context) int {
	defer catchInterruptsSoChildrenKeepDefault()()
	defer sh.exitOnTermination(ctx)()
	sh.runStartupFiles(ctx)

	in := &interactiveShell{shell: sh}
	editor, err := repl.New(in.editorConfig())
	if err != nil {
		fmt.Fprintf(sh.stderr, "tbdsh: init editor: %v\n", err)
		return 1
	}
	defer editor.Close()
	defer sh.session.RunOnExitHooks(ctx)
	in.editor = editor
	sh.session.SetHistory(editor.History())
	return in.loop(ctx)
}

func catchInterruptsSoChildrenKeepDefault() (stop func()) {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	return func() { signal.Stop(interrupts) }
}

func (sh *shell) exitOnTermination(ctx context.Context) (stop func()) {
	received := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(received, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		defer close(done)
		sig, ok := <-received
		if !ok {
			return
		}
		repl.RestoreActiveTerminal()
		sh.session.RunOnExitHooks(ctx)
		if number, ok := sig.(syscall.Signal); ok {
			os.Exit(128 + int(number))
		}
		os.Exit(1)
	}()
	return func() {
		signal.Stop(received)
		close(received)
		<-done
	}
}

func (in *interactiveShell) editorConfig() repl.Config {
	inFile, _ := in.stdin.(*os.File)
	outFile, _ := in.stdout.(*os.File)
	builtins := in.session.BuiltinNames()
	return repl.Config{
		In:                   inFile,
		Out:                  outFile,
		PromptFunc:           in.prompt,
		RightPromptFunc:      in.rightPrompt,
		AsyncRightPromptFunc: in.gitStatus,
		CurrentDirFunc:       in.session.Cwd,
		Complete:             in.session.Complete,
		NeedsContinuation:    syntax.NeedsContinuation,
		AbbrevFunc:           in.session.LookupAbbr,
		ViMode:               in.viMode(),
		OSCIntegration:       in.color && os.Getenv("TBDSH_OSC") != "0",
		Builtins:             builtins,
		Operators:            in.session.OperatorNames(),
		Keywords:             syntax.Keywords(),
		IsUnitLiteral:        isUnitLiteral,
		HistoryPath:          repl.DefaultHistoryPath(),
		CommandExists:        commandLookup(builtins),
	}
}

func (in *interactiveShell) prompt() string {
	if in.continuing.Load() {
		return continuationPrompt
	}
	return repl.DefaultPrompt(in.session.Cwd(), in.session.LastExitCode())
}

func (in *interactiveShell) rightPrompt() string {
	if in.continuing.Load() {
		return ""
	}
	return repl.FormatRightPrompt(in.last.elapsed, in.last.rows, in.last.cols)
}

func (in *interactiveShell) gitStatus(ctx context.Context) string {
	if in.continuing.Load() {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, gitStatusTimeout)
	defer cancel()
	return repl.ReadGitStatus(ctx, in.session.Cwd())
}

func (in *interactiveShell) viMode() bool {
	return strings.EqualFold(in.session.GetEnv("TBDSH_EDIT_MODE"), "vi")
}

func commandLookup(builtins []string) func(string) bool {
	known := make(map[string]bool, len(builtins))
	for _, name := range builtins {
		known[name] = true
	}
	return func(name string) bool {
		if known[name] {
			return true
		}
		_, err := exec.LookPath(name)
		return err == nil
	}
}

func isUnitLiteral(text string) bool {
	const digits = "0123456789"
	if text == "" || !strings.ContainsRune(digits, rune(text[0])) || strings.ContainsRune(digits+".", rune(text[len(text)-1])) {
		return false
	}
	_, isSize := table.ParseByteSize(text)
	_, isDuration := table.ParseDuration(text)
	return isSize || isDuration
}

func (in *interactiveShell) loop(ctx context.Context) int {
	for {
		if !in.continuing.Load() {
			in.session.RunPreCmdHooks(ctx)
		}
		in.editor.SetViMode(in.viMode())
		line, err := in.editor.ReadLine()
		if isEndOfInput(err) {
			return in.session.LastExitCode()
		}
		if err != nil {
			fmt.Fprintf(in.stderr, "tbdsh: read line: %v\n", err)
			continue
		}
		src, complete := in.appendLine(line)
		if !complete || strings.TrimSpace(src) == "" {
			continue
		}
		in.runCommand(ctx, src)
		if requested, code := in.session.IsExitRequested(); requested {
			return code
		}
	}
}

func isEndOfInput(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, syscall.EIO) || errors.Is(err, os.ErrClosed)
}

func (in *interactiveShell) appendLine(line string) (src string, complete bool) {
	if in.pending.Len() > 0 {
		in.pending.WriteByte('\n')
	}
	in.pending.WriteString(line)
	src = in.pending.String()
	complete = !syntax.NeedsContinuation(src)
	in.continuing.Store(!complete)
	if complete {
		in.pending.Reset()
	}
	return src, complete
}

func (in *interactiveShell) runCommand(ctx context.Context, src string) {
	dir := in.session.Cwd()
	redacted := redactSecrets(strings.TrimSpace(src))
	in.session.RunPreExecHooks(ctx, redacted)
	in.editor.EmitCommandStart()

	commandCtx, cancel := signal.NotifyContext(ctx, os.Interrupt)
	res := in.execute(commandCtx, src)
	if commandCtx.Err() != nil && res.ExitCode == 0 {
		res.ExitCode = exitCodeInterrupted
	}
	cancel()
	in.editor.EmitCommandEnd(res.ExitCode)

	in.editor.AddHistoryRecord(repl.HistoryEntry{
		Command:    redacted,
		Dir:        dir,
		Timestamp:  time.Now(),
		ExitCode:   res.ExitCode,
		DurationMs: res.Elapsed.Milliseconds(),
		Rows:       res.Rows,
		HasRows:    res.Table != nil,
	})
	in.session.SetHistory(in.editor.History())

	in.last = commandSummary{elapsed: res.Elapsed}
	if res.Table != nil {
		in.last.rows, in.last.cols = res.Rows, len(res.Table.Cols)
	}
}
