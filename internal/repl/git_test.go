package repl

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadGitBranch_HeadContents(t *testing.T) {
	cases := map[string]string{
		"ref: refs/heads/main\n":                     "main",
		"ref: refs/heads/feat/x\n":                   "feat/x",
		"ref: refs/tags/v1\n":                        "refs/tags/v1",
		"abcdef1234567890abcdef1234567890abcdef12\n": "abcdef1",
		"\n": "",
	}
	for head, want := range cases {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, ".git", "HEAD"), head)
		nested := filepath.Join(root, "a", "b")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := readGitBranch(nested); got != want {
			t.Errorf("HEAD %q: branch = %q, want %q", head, got, want)
		}
	}
}

func TestReadGitBranch_LinkedWorktree_FollowsGitdir(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "store", "HEAD"), "ref: refs/heads/linked\n")
	writeFile(t, filepath.Join(root, "work", ".git"), "gitdir: ../store\n")
	if got := readGitBranch(filepath.Join(root, "work")); got != "linked" {
		t.Fatalf("branch = %q, want linked", got)
	}
}

func TestReadGitStatus_OutsideRepository_IsEmpty(t *testing.T) {
	if got := ReadGitStatus(context.Background(), t.TempDir()); got != "" {
		t.Fatalf("status = %q, want empty", got)
	}
}

func TestParseGitStatus_PorcelainOutput(t *testing.T) {
	cases := map[string]string{
		"## main...origin/main\n":                              "",
		"## main...origin/main [gone]\n":                       "",
		"## main\n M file.go\n":                                "*",
		"## main\n?? new.go\n":                                 "*",
		"## main\nM  file.go\n":                                "+",
		"## main\nMM file.go\n":                                "+*",
		"## main...origin/main [behind 3]\n":                   "↓3",
		"## main...origin/main [ahead 2, behind 1]\n M a.go\n": "* ↑2 ↓1",
	}
	for raw, want := range cases {
		if got := stripANSI(parseGitStatus(raw).format()); got != want {
			t.Errorf("status of %q = %q, want %q", raw, got, want)
		}
	}
}
