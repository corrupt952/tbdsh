package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/repl"
)

func execAll(t *testing.T, s *Session, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if res := s.Exec(context.Background(), line); res.ExitCode != 0 {
			t.Fatalf("%s: code=%d err=%v", line, res.ExitCode, res.Err)
		}
	}
}

func TestExportBuiltin_ReachedThroughAVariable_SetsOnlyNamedValues(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	s.storeSecret("TOKEN", "hidden")
	execAll(t, s, "x=export", "$x A=1 TOKEN=leak")
	env := s.Env()
	if env["A"] != "1" {
		t.Errorf("A = %q", env["A"])
	}
	if _, ok := env["TOKEN"]; ok {
		t.Errorf("a secret name reached the environment")
	}
}

func TestUnset_EnvironmentShellAndTableVariables_RemovesAll(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	execAll(t, s, "export A=1", "B=2", "unset A B missing")
	if _, ok := s.Env()["A"]; ok {
		t.Errorf("A is still exported")
	}
	stdout.Reset()
	execAll(t, s, "echo \"[$A$B]\"")
	if stdout.String() != "[]\n" {
		t.Errorf("stdout=%q", stdout.String())
	}
}

func TestHistory_Entries_ListsThemNumbered(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	s.SetHistory([]repl.HistoryEntry{{Command: "ls"}, {Command: "pwd"}})
	execAll(t, s, "history")
	if want := "    1  ls\n    2  pwd\n"; stdout.String() != want {
		t.Fatalf("stdout=%q, want %q", stdout.String(), want)
	}
}

func TestReplMode_SetAndShow_AcceptsOnlyViAndEmacs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	s.SetEnv("TBDSH_EDIT_MODE", "")
	execAll(t, s, "repl-mode", "repl-mode VI", "repl-mode")
	if want := "emacs\nvi\n"; stdout.String() != want {
		t.Fatalf("stdout=%q, want %q", stdout.String(), want)
	}
	if res := s.Exec(context.Background(), "repl-mode nano"); res.ExitCode != 1 {
		t.Fatalf("repl-mode nano: code=%d", res.ExitCode)
	}
	if got := s.GetEnv("TBDSH_EDIT_MODE"); got != "vi" {
		t.Fatalf("mode = %q after a rejected value", got)
	}
}

func TestSecret_UnsetAndList_NeverPrintsTheValue(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	execAll(t, s, "secret set TOKEN hush", "secret list", "env", "secret unset TOKEN", "secret list")
	if out := stdout.String(); strings.Contains(out, "hush") || strings.Count(out, "TOKEN=<redacted>") != 1 {
		t.Fatalf("stdout=%q", out)
	}
	for _, line := range []string{"secret set TOKEN", "secret set 'A=B' hush", "secret set TOKEN hush extra", "secret hush"} {
		stderr.Reset()
		res := s.Exec(context.Background(), line)
		if res.ExitCode == 0 || strings.Contains(stderr.String(), "env-apply") {
			t.Errorf("%s: code=%d stderr=%q", line, res.ExitCode, stderr.String())
		}
		if line != "secret hush" && strings.Contains(stderr.String(), "hush") {
			t.Errorf("%s: stderr prints the value: %q", line, stderr.String())
		}
	}
}

func TestNode_ListAndRemove_ShowsRegisteredAddresses(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	execAll(t, s, "nodes add b host2:1", "nodes add a host1:1", "nodes list", "nodes remove a", "nodes")
	if want := "a\thost1:1\nb\thost2:1\nb\thost2:1\n"; stdout.String() != want {
		t.Fatalf("stdout=%q, want %q", stdout.String(), want)
	}
}

func TestEnvApply_ShellVariableOfTheSameName_IsReplacedAndRestored(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	execAll(t, s, "A=local", "B=kept", `env-apply -q '{"A":"applied","B":null}'`, `echo "$A/$B"`, "env-rollback", `echo "$A/$B"`)
	if got := stdout.String(); !strings.HasPrefix(got, "applied/\n") || !strings.HasSuffix(got, "local/kept\n") {
		t.Fatalf("stdout=%q", got)
	}
}

func TestZ_CorruptHistoryFile_IsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	data := writeFixture(t, t.TempDir(), "z.json", `[{"path": "/kept", "visits": 9,`)
	var stdout, stderr bytes.Buffer
	s := newLineSession(dir, &stdout, &stderr)
	s.SetEnv("TBDSH_Z_FILE", data)
	execAll(t, s, "cd .")
	after, err := os.ReadFile(data)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != `[{"path": "/kept", "visits": 9,` {
		t.Fatalf("history file was rewritten: %s", after)
	}
	if !strings.Contains(stderr.String(), "directory history not saved") {
		t.Fatalf("stderr=%q", stderr.String())
	}
}

func TestWrite_FormatWithoutAWriter_FailsAndCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "t.csv", "a\n1\n")
	for _, name := range []string{"o.yaml", "o.yml", "o.toml"} {
		run := runLine(dir, "open t.csv | write "+name)
		if run.code == 0 || !strings.Contains(run.message(), "cannot write") {
			t.Errorf("%s: code=%d message=%q", name, run.code, run.message())
		}
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s was created", name)
		}
	}
}

func TestFromTable_AlignedText_BuildsTheColumns(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "ps.txt", "PID   NAME\n1     init\n20    sh\n")
	run := runLine(dir, "cat ps.txt | from-table")
	if run.err != nil || run.table == nil {
		t.Fatalf("err=%v", run.err)
	}
	if got := columnStrings(run.table, "name"); strings.Join(got, ",") != "init,sh" {
		t.Fatalf("name = %q, columns %q", got, tableColumnNames(run.table))
	}
}
