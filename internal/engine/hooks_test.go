package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func newCSVSession(t *testing.T) (*Session, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	s := NewSession(Options{
		Stdin:  bytes.NewReader(nil),
		Stdout: &stdout,
		Stderr: &stderr,
		Format: "csv",
	})
	return s, &stdout, &stderr
}

func TestHook_EachKind_RunsAtItsPointAndCanBeRemoved(t *testing.T) {
	ctx := context.Background()
	s, stdout, _ := newCSVSession(t)
	execAll(t, s,
		`hook add preexec 'echo PRE:$TBDSH_CMD'`,
		`hook add on-exit echo EXITING`,
		`hook add precmd echo PRECMD`,
	)

	stdout.Reset()
	execAll(t, s, `hook list`)
	for _, want := range []string{"preexec\techo PRE:$TBDSH_CMD", "on-exit\techo EXITING", "precmd\techo PRECMD"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("hook list missing %q in:\n%s", want, stdout.String())
		}
	}

	s.SetEnv("TBDSH_CMD", "orig")
	stdout.Reset()
	s.RunPreExecHooks(ctx, "ls -la")
	if !strings.Contains(stdout.String(), "PRE:ls -la") {
		t.Fatalf("preexec output = %q", stdout.String())
	}
	if got := s.Env()["TBDSH_CMD"]; got != "orig" {
		t.Fatalf("TBDSH_CMD = %q, want the value restored", got)
	}

	stdout.Reset()
	s.RunOnExitHooks(ctx)
	if !strings.Contains(stdout.String(), "EXITING") {
		t.Fatalf("on-exit output = %q", stdout.String())
	}

	s.mu.Lock()
	s.hooks[preexecHook].running = true
	s.mu.Unlock()
	stdout.Reset()
	s.RunPreExecHooks(ctx, "should-skip")
	if stdout.Len() != 0 {
		t.Fatalf("preexec ran while guarded: %q", stdout.String())
	}
	s.RunPreCmdHooks(ctx)
	if !strings.Contains(stdout.String(), "PRECMD") {
		t.Fatalf("the preexec guard blocked precmd: %q", stdout.String())
	}
	s.mu.Lock()
	s.hooks[preexecHook].running = false
	s.mu.Unlock()

	execAll(t, s, `hook rm on-exit echo EXITING`)
	stdout.Reset()
	s.RunOnExitHooks(ctx)
	if stdout.Len() != 0 {
		t.Fatalf("a removed hook ran: %q", stdout.String())
	}
}

func TestHook_RunsBetweenCommands_PreservesStatusLastTableAndExit(t *testing.T) {
	ctx := context.Background()
	s, stdout, stderr := newCSVSession(t)
	if _, code, err := s.EvalString(ctx, `echo "a,b\n1,2" | from-csv`); err != nil || code != 0 {
		t.Fatalf("seed table failed: %v", err)
	}
	execAll(t, s,
		`hook add preexec 'true'`,
		`hook add precmd 'echo "x\n1" | from-csv'`,
		`hook add precmd 'where ('`,
		`hook add on-exit echo BYE_AFTER_EXIT`,
	)

	s.mu.Lock()
	s.lastExitCode = 42
	origTbl := s.lastTable
	s.mu.Unlock()

	check := func(stage string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.lastExitCode != 42 || s.lastTable != origTbl {
			t.Fatalf("%s changed the state: exit=%d tbl=%v", stage, s.lastExitCode, s.lastTable)
		}
	}
	s.RunPreExecHooks(ctx, "cmd")
	check("preexec")
	stderr.Reset()
	s.RunPreCmdHooks(ctx)
	check("precmd")
	if !strings.Contains(stderr.String(), "hook (precmd):") {
		t.Fatalf("stderr=%q, want the precmd error", stderr.String())
	}

	s.mu.Lock()
	s.exitRequested = true
	s.flow = flowExit
	s.mu.Unlock()
	stdout.Reset()
	s.RunOnExitHooks(ctx)
	if !strings.Contains(stdout.String(), "BYE_AFTER_EXIT") {
		t.Fatalf("on-exit did not run after exit: %q", stdout.String())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.exitRequested {
		t.Fatalf("the exit request was lost")
	}
}
