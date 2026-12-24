package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectoryHistory_SaveFailure_IsReported(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	blocker := writeFixture(t, dir, "file", "x")
	var stdout, stderr bytes.Buffer
	s := newLineSession(dir, &stdout, &stderr)
	s.SetEnv("TBDSH_Z_FILE", filepath.Join(blocker, "z.json"))
	res := s.Exec(context.Background(), `cd sub; pwd`)
	if res.ExitCode != 0 || !strings.HasSuffix(strings.TrimSpace(stdout.String()), "sub") {
		t.Errorf("cd did not change the directory: code=%d stdout=%q", res.ExitCode, stdout.String())
	}
	if !strings.Contains(stderr.String(), "history not saved") {
		t.Errorf("stderr=%q, want the save failure", stderr.String())
	}
}

func TestDirectoryHistory_Visit_IsSavedAndCounted(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	s := newLineSession(dir, &stdout, &stderr)
	s.SetEnv("TBDSH_Z_FILE", filepath.Join(dir, "z.json"))
	s.Exec(context.Background(), `cd sub; cd ..; cd sub`)
	visits := make(map[string]int64)
	entries, err := loadZEntries(filepath.Join(dir, "z.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		visits[filepath.Base(entry.Path)] = entry.Visits
	}
	if visits["sub"] != 2 || stderr.Len() != 0 {
		t.Errorf("visits=%v stderr=%q, want 2 visits to sub", visits, stderr.String())
	}
}
