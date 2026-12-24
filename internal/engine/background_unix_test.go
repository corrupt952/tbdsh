//go:build unix

package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func execWithin(t *testing.T, s *Session, ctx context.Context, limit time.Duration, script string) Result {
	t.Helper()
	done := make(chan Result, 1)
	go func() { done <- s.Exec(ctx, script) }()
	select {
	case res := <-done:
		return res
	case <-time.After(limit):
		t.Fatalf("%q did not return within %s", script, limit)
		return Result{}
	}
}

func jobsListing(s *Session) string {
	var buf bytes.Buffer
	s.builtinJobs(&buf)
	return buf.String()
}

func waitForJobState(t *testing.T, s *Session, want jobState) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		state := jobRunning
		if len(s.jobs) > 0 {
			state = s.jobs[0].state
		}
		s.mu.Unlock()
		if state == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job did not become %v: %s", want, jobsListing(s))
}

func TestBackground_InShellPipeline_RunsAsJob(t *testing.T) {
	cases := []struct {
		name   string
		setup  string
		script string
		want   string
	}{
		{"function", `fn slow() { sleep 0.6; echo finished }`, `slow &`, "finished"},
		{"function into external", `fn slow() { sleep 0.6; echo finished }`, `slow | cat &`, "finished"},
		{"table pipeline", `true`, `sh -c 'sleep 0.6; echo finished' | lines | where line != "" &`, "finished"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, out, errBuf := newTestSession(t)
			ctx := context.Background()
			s.Exec(ctx, tc.setup)
			start := time.Now()
			res := execWithin(t, s, ctx, 5*time.Second, tc.script)
			if elapsed := time.Since(start); elapsed > 400*time.Millisecond {
				t.Fatalf("ran in the foreground for %s", elapsed)
			}
			if res.Err != nil || res.ExitCode != 0 {
				t.Fatalf("code=%d err=%v", res.ExitCode, res.Err)
			}
			if listing := jobsListing(s); !strings.Contains(listing, "Running") {
				t.Fatalf("job is not listed as running: %q", listing)
			}
			if res := execWithin(t, s, ctx, 5*time.Second, `wait`); res.ExitCode != 0 {
				t.Fatalf("wait returned %d (stderr=%q)", res.ExitCode, errBuf.String())
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Fatalf("stdout=%q stderr=%q", out.String(), errBuf.String())
			}
			if listing := jobsListing(s); !strings.Contains(listing, "Done") {
				t.Fatalf("job is not listed as done: %q", listing)
			}
		})
	}
}

func TestBackground_InShellPipelineFails_WaitReturnsExitCode(t *testing.T) {
	s, _, _ := newTestSession(t)
	ctx := context.Background()
	execWithin(t, s, ctx, 5*time.Second, `fn bad() { sleep 0.1; return 7 }; bad &`)
	if res := execWithin(t, s, ctx, 5*time.Second, `wait %1`); res.ExitCode != 7 {
		t.Fatalf("wait %%1 returned %d, want 7", res.ExitCode)
	}
}

func TestBackground_InShellPipelineAssignsVariable_LeavesParentUnchanged(t *testing.T) {
	s, out, _ := newTestSession(t)
	ctx := context.Background()
	execWithin(t, s, ctx, 5*time.Second, `v=parent; fn set() { v=child; cd / }; set &`)
	cwd := s.Cwd()
	execWithin(t, s, ctx, 5*time.Second, `wait; echo $v`)
	if !strings.HasSuffix(out.String(), "parent\n") || s.Cwd() != cwd {
		t.Fatalf("stdout=%q cwd=%q", out.String(), s.Cwd())
	}
}

func TestKill_InShellJob_StopsJob(t *testing.T) {
	s, out, errBuf := newTestSession(t)
	ctx := context.Background()
	execWithin(t, s, ctx, 5*time.Second, `fn slow() { sleep 30; echo finished }; slow &`)
	if res := execWithin(t, s, ctx, 5*time.Second, `kill %1`); res.ExitCode != 0 {
		t.Fatalf("kill returned %d: %q", res.ExitCode, errBuf.String())
	}
	if res := execWithin(t, s, ctx, 5*time.Second, `wait %1`); res.ExitCode != 128+int(syscall.SIGTERM) {
		t.Fatalf("wait returned %d, want %d", res.ExitCode, 128+int(syscall.SIGTERM))
	}
	if strings.Contains(out.String(), "finished") {
		t.Fatalf("killed job kept running: %q", out.String())
	}
}

func TestKill_UnsupportedSignal_ReportsError(t *testing.T) {
	s, _, errBuf := newTestSession(t)
	ctx := context.Background()
	execWithin(t, s, ctx, 5*time.Second, `fn slow() { sleep 30 }; slow &`)
	for _, script := range []string{`kill -NOPE %1`, `kill -STOP %1`, `fg %1`, `bg %1`} {
		errBuf.Reset()
		if res := execWithin(t, s, ctx, 5*time.Second, script); res.ExitCode == 0 || errBuf.Len() == 0 {
			t.Errorf("%q: code=%d stderr=%q", script, res.ExitCode, errBuf.String())
		}
	}
	execWithin(t, s, ctx, 5*time.Second, `kill -KILL %1; wait`)
}

func TestLastBackgroundParameter_InShellJob_NamesJob(t *testing.T) {
	s, out, _ := newTestSession(t)
	execWithin(t, s, context.Background(), 5*time.Second, `fn bad() { sleep 0.1; return 6 }; bad & p=$!; wait $p; echo "$p:$?"`)
	if out.String() != "%1:6\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestWait_SeveralTargets_ReturnsLastExitCode(t *testing.T) {
	s, _, _ := newTestSession(t)
	res := execWithin(t, s, context.Background(), 5*time.Second, `sh -c 'exit 3' & sh -c 'exit 4' & wait %2 %1`)
	if res.ExitCode != 3 {
		t.Fatalf("got %d, want 3", res.ExitCode)
	}
}

func TestCommandSubstitution_BackgroundJobInside_WaitsForOutput(t *testing.T) {
	for _, script := range []string{
		`fn slow() { sleep 0.2; echo late }; echo "$(slow & echo early)"`,
		`echo "$(sh -c 'sleep 0.2; echo late' & echo early)"`,
	} {
		s, out, _ := newTestSession(t)
		execWithin(t, s, context.Background(), 5*time.Second, script)
		if out.String() != "early\nlate\n" {
			t.Errorf("%q: got %q", script, out.String())
		}
	}
}

func TestBackground_ProcessSubstitution_KeepsFileUntilRead(t *testing.T) {
	s, out, errBuf := newTestSession(t)
	execWithin(t, s, context.Background(), 5*time.Second, `sh -c 'sleep 0.2; cat "$0"' <(echo content) & wait`)
	if out.String() != "content\n" {
		t.Fatalf("stdout=%q stderr=%q", out.String(), errBuf.String())
	}
}

func TestWait_JobStartedByShellJob_WaitsForBoth(t *testing.T) {
	s, out, _ := newTestSession(t)
	execWithin(t, s, context.Background(), 5*time.Second, `fn inner() { sleep 0.3; echo inner }; fn outer() { inner & echo outer }; outer & wait`)
	if out.String() != "outer\ninner\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestSessionClose_InteractiveSession_CancelsShellJobs(t *testing.T) {
	s, out, _ := newTestSession(t)
	execWithin(t, s, context.Background(), 5*time.Second, `fn slow() { sleep 30; echo finished }; slow &`)
	s.opts.Interactive = true
	s.Close()
	if res := execWithin(t, s, context.Background(), 5*time.Second, `wait`); res.ExitCode == 0 || out.Len() != 0 {
		t.Fatalf("code=%d stdout=%q", res.ExitCode, out.String())
	}
}

func TestSessionClose_RunningShellJob_WaitsForCompletion(t *testing.T) {
	s, out, _ := newTestSession(t)
	execWithin(t, s, context.Background(), 5*time.Second, `fn slow() { sleep 0.3; echo finished }; slow &`)
	s.Close()
	if out.String() != "finished\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestBackground_StartedInReadOnlySandbox_StaysReadOnly(t *testing.T) {
	s, _, _ := newTestSession(t)
	ctx := context.Background()
	target := filepath.Join(t.TempDir(), "leak.txt")
	execWithin(t, s, ctx, 5*time.Second, `sandbox --ro { watch --count 2 -n 300ms "echo x" | lines | where line != "" | write "`+target+`" & }`)
	time.Sleep(700 * time.Millisecond)
	execWithin(t, s, ctx, 5*time.Second, `wait`)
	if _, err := os.Stat(target); err == nil {
		t.Fatalf("background pipeline escaped the read-only scope and wrote %s", target)
	}
}

func TestBackground_TablePipelineWritingInReadOnlySandbox_CreatesNoFile(t *testing.T) {
	s, _, errBuf := newTestSession(t)
	s.cwd = writeFruitCSV(t)
	execWithin(t, s, context.Background(), 5*time.Second, `sandbox --ro { open a.csv | where v > 1 | write out.csv & }; wait`)
	if _, err := os.Stat(filepath.Join(s.cwd, "out.csv")); err == nil {
		t.Fatalf("background pipeline wrote out.csv from the read-only scope")
	}
	if !strings.Contains(errBuf.String(), "read-only") {
		t.Fatalf("stderr does not explain the refusal: %q", errBuf.String())
	}
}

func startStoppedJob(t *testing.T) (*Session, *bytes.Buffer) {
	t.Helper()
	s, _, errBuf := newTestSession(t)
	s.Exec(context.Background(), `sleep 30 &`)
	pid := s.lastBGPID
	if pid <= 0 {
		t.Fatalf("no background pid")
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	waitForJobState(t, s, jobStopped)
	return s, errBuf
}

func TestWait_StoppedJob_ReturnsWithNotice(t *testing.T) {
	for _, script := range []string{`wait`, `wait %1`, `wait $!`} {
		t.Run(script, func(t *testing.T) {
			s, errBuf := startStoppedJob(t)
			execWithin(t, s, context.Background(), 3*time.Second, script)
			if !strings.Contains(errBuf.String(), "stopped") {
				t.Fatalf("stderr does not mention the stopped job: %q", errBuf.String())
			}
		})
	}
}

func TestWait_ContextCanceled_Returns(t *testing.T) {
	for _, script := range []string{`wait`, `wait %1`} {
		t.Run(script, func(t *testing.T) {
			s, _, _ := newTestSession(t)
			s.Exec(context.Background(), `sleep 30 &`)
			pid := s.lastBGPID
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(200*time.Millisecond, cancel)
			if res := execWithin(t, s, ctx, 3*time.Second, script); res.ExitCode != 130 {
				t.Fatalf("got exit code %d, want 130", res.ExitCode)
			}
		})
	}
}
