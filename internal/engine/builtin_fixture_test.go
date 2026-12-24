package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

type lineRun struct {
	stdout string
	stderr string
	table  *table.Table
	code   int
	err    error
}

func (r lineRun) message() string {
	if r.err != nil {
		return r.stderr + r.err.Error()
	}
	return r.stderr
}

func newLineSession(dir string, stdout, stderr *bytes.Buffer) *Session {
	s := NewSession(Options{Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr, Format: "csv"})
	s.SetEnv("TBDSH_Z_FILE", "")
	s.cwd = dir
	return s
}

func runLine(dir, line string) lineRun {
	var stdout, stderr bytes.Buffer
	res := newLineSession(dir, &stdout, &stderr).Exec(context.Background(), line)
	return lineRun{stdout: stdout.String(), stderr: stderr.String(), table: res.Table, code: res.ExitCode, err: res.Err}
}

func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func installOnly(t *testing.T, scripts map[string]string) {
	t.Helper()
	bin := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

func columnStrings(tbl *table.Table, name string) []string {
	if tbl == nil {
		return nil
	}
	ci := tbl.FindCol(name)
	if ci < 0 {
		return nil
	}
	out := make([]string, 0, tbl.RowCount())
	for r := 0; r < tbl.RowCount(); r++ {
		out = append(out, tbl.Cols[ci].CellRawString(r))
	}
	return out
}

func tableColumnNames(tbl *table.Table) []string {
	names := make([]string, 0, len(tbl.Cols))
	for i := range tbl.Cols {
		names = append(names, tbl.Cols[i].Name)
	}
	return names
}
