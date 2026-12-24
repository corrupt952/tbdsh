package repl

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git %v: %v: %s", args, err, out)
	}
}

func TestReadGitStatus_WorkingTreeStates_AreMarkedWithoutWritingTheIndex(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "--template=", "-b", "main")
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "f")
	gitIn(t, dir, "commit", "-m", "x")
	if got := ReadGitStatus(context.Background(), dir); got != "" {
		t.Errorf("clean = %q", got)
	}

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	ReadGitStatus(context.Background(), dir)
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("reading the status rewrote the index")
	}

	if err := os.WriteFile(file, []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := stripANSI(ReadGitStatus(context.Background(), dir)); got != "*" {
		t.Errorf("modified = %q", got)
	}
	gitIn(t, dir, "add", "f")
	if got := stripANSI(ReadGitStatus(context.Background(), dir)); got != "+" {
		t.Errorf("staged = %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := ReadGitStatus(ctx, dir); strings.TrimSpace(got) != "" {
		t.Errorf("canceled = %q", got)
	}
}
