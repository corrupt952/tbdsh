package engine

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReadOnlyScope_HookAdd_RegistersNothing(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "created")
	var stdout, stderr bytes.Buffer
	s := newLineSession(dir, &stdout, &stderr)
	res := s.Exec(context.Background(), `sandbox --ro { hook add on-exit 'echo x > `+marker+`' }`)
	if res.ExitCode == 0 {
		t.Errorf("hook add in a read-only scope exited 0")
	}
	s.RunOnExitHooks(context.Background())
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("on-exit hook registered in a read-only scope created %s", marker)
	}
}

func TestReadOnlyScope_HookRemoval_KeepsHooks(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	s.Exec(context.Background(), `hook add precmd 'echo kept'`)
	for _, line := range []string{`sandbox --ro { hook rm precmd 0 }`, `sandbox --ro { hook clear }`} {
		if res := s.Exec(context.Background(), line); res.ExitCode == 0 {
			t.Errorf("%s exited 0", line)
		}
	}
	stdout.Reset()
	if res := s.Exec(context.Background(), `sandbox --ro { hook list }`); res.ExitCode != 0 {
		t.Errorf("hook list in a read-only scope exited %d", res.ExitCode)
	}
	if !strings.Contains(stdout.String(), "echo kept") {
		t.Fatalf("hook was removed from a read-only scope: %q", stdout.String())
	}
}

func TestReadOnlyScope_Kill_LeavesProcessRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals are not available on windows")
	}
	child := exec.Command("sleep", "30")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		_ = child.Wait()
		close(exited)
	}()
	defer func() {
		_ = child.Process.Kill()
		<-exited
	}()

	run := runLine(t.TempDir(), `sandbox --ro { kill `+strconv.Itoa(child.Process.Pid)+` }`)
	if run.code == 0 {
		t.Errorf("kill in a read-only scope exited 0")
	}
	select {
	case <-exited:
		t.Fatal("kill in a read-only scope stopped the process")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestReadOnlyScope_BlockedBuiltins_Fail(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "out")
	for _, line := range []string{
		`echo x | write ` + target,
		`echo x | tee ` + target,
		`command touch ` + target,
		`fg`,
		`bg`,
		`disown`,
		`complete --cobra sometool`,
		`http delete http://127.0.0.1:1/`,
	} {
		run := runLine(dir, `sandbox --ro { `+line+` }`)
		if message := run.message(); run.code == 0 || !strings.Contains(message, "blocked in read-only") {
			t.Errorf("%s: code=%d message=%q, want a read-only denial", line, run.code, message)
		}
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("a blocked builtin created %s", target)
	}
}

func TestReadOnlyScope_SortWithExternalOnlyFlag_Fails(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "n.txt", "10\n9\n")
	run := runLine(dir, `sandbox --ro { sort -n n.txt }`)
	if run.code != 2 || !strings.Contains(run.stderr, "-n") {
		t.Errorf("sort -n: stdout=%q stderr=%q code=%d, want an error naming -n", run.stdout, run.stderr, run.code)
	}
	if run := runLine(dir, `sandbox --ro { sort -r n.txt }`); run.code != 0 || run.stdout != "9\n10\n" {
		t.Errorf("sort -r: stdout=%q code=%d", run.stdout, run.code)
	}
}

func TestReadOnlyScope_Complete_BlocksRegistrationAndAllowsListing(t *testing.T) {
	dir := t.TempDir()
	if run := runLine(dir, `sandbox --ro { complete foo bar baz }`); run.code == 0 || !strings.Contains(run.message(), "blocked in read-only") {
		t.Errorf("complete: code=%d message=%q", run.code, run.message())
	}
	if run := runLine(dir, `sandbox --ro { complete -l }`); run.code != 0 {
		t.Errorf("complete -l: code=%d message=%q", run.code, run.message())
	}
}

func TestReadOnlyScope_ExternalPipeline_IsBlocked(t *testing.T) {
	for _, line := range []string{`sandbox --ro { echo hi | cat }`, `sandbox --ro { yes | take 1 }`} {
		if run := runLine(t.TempDir(), line); run.code == 0 && run.err == nil {
			t.Errorf("%s was allowed", line)
		}
	}
}

func TestReadOnlyScope_CommandLookup_IsAllowed(t *testing.T) {
	run := runLine(t.TempDir(), `sandbox --ro { command -v ls }`)
	if run.code != 0 || strings.TrimSpace(run.stdout) != "ls" {
		t.Fatalf("command -v: stdout=%q code=%d err=%v", run.stdout, run.code, run.err)
	}
}
