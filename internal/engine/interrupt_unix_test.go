//go:build unix

package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestInterruptedCommand_InInteractiveShell_StopsEverythingAroundIt(t *testing.T) {
	const interrupted = "sh -c 'kill -INT $$'"
	for _, src := range []string{
		"while true { " + interrupted + " }",
		"for i in 1 2 3 { " + interrupted + "; echo after }",
		"while " + interrupted + " { echo after }; echo after",
		"if " + interrupted + " { echo after } else { echo after }",
		"fn f { " + interrupted + "; echo after }; f; echo after",
		"try { " + interrupted + " } catch { echo after }",
		interrupted + " || echo after",
		"cat /dev/null | " + interrupted + "; echo after",
		"echo $(" + interrupted + "); echo after",
		"watch -n 10ms { " + interrupted + " }; echo after",
		"watch -n 10ms --stream { " + interrupted + " }; echo after",
	} {
		var stdout, stderr bytes.Buffer
		s := NewSession(Options{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Interactive: true})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		res := s.Exec(ctx, src)
		if ctx.Err() != nil || res.ExitCode != exitInterrupted || strings.Contains(stdout.String(), "after") {
			t.Errorf("%s: timed out=%v code=%d stdout=%.200q", src, ctx.Err() != nil, res.ExitCode, stdout.String())
		}
		stdout.Reset()
		if s.Exec(context.Background(), "echo next"); stdout.String() != "next\n" {
			t.Errorf("%s: the next command printed %q", src, stdout.String())
		}
		cancel()
		s.Close()
	}
}

func TestInterruptedCommand_InScript_LetsTheScriptContinue(t *testing.T) {
	s, stdout, _ := newTestSession(t)
	if s.Exec(context.Background(), "sh -c 'kill -INT $$'; echo $?"); stdout.String() != "130\n" {
		t.Errorf("stdout = %q, want 130", stdout.String())
	}
}
