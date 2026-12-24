package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type shellRun struct {
	stdout string
	stderr string
	result Result
}

func runShell(t *testing.T, dir, script string) shellRun {
	t.Helper()
	s, out, errBuf := newTestSession(t)
	if dir != "" {
		s.cwd = dir
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res := s.Exec(ctx, script)
	return shellRun{stdout: out.String(), stderr: errBuf.String(), result: res}
}

func writeFruitCSV(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.csv"), []byte("name,v\napple,1\nbanana,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestExec_TableStatementNotLast_PrintsTableBeforeNextStatement(t *testing.T) {
	dir := writeFruitCSV(t)
	cases := []struct {
		name   string
		script string
		want   []string
	}{
		{"semicolon", `open a.csv; echo hi`, []string{"apple", "banana", "hi"}},
		{"and list", `open a.csv && echo hi`, []string{"apple", "banana", "hi"}},
		{"if body", `if true { open a.csv; echo hi }`, []string{"apple", "banana", "hi"}},
		{"function body", `fn f() { open a.csv; echo hi }; f`, []string{"apple", "banana", "hi"}},
		{"command substitution", `echo "[$(open a.csv; echo hi)]"`, []string{"[", "apple", "banana", "hi]"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runShell(t, dir, tc.script)
			if got.result.Err != nil || got.result.ExitCode != 0 {
				t.Fatalf("code=%d err=%v stderr=%q", got.result.ExitCode, got.result.Err, got.stderr)
			}
			assertInOrder(t, got.stdout, tc.want)
		})
	}
}

func assertInOrder(t *testing.T, text string, want []string) {
	t.Helper()
	pos := 0
	for _, w := range want {
		idx := strings.Index(text[pos:], w)
		if idx < 0 {
			t.Fatalf("missing %q after offset %d in %q", w, pos, text)
		}
		pos += idx + len(w)
	}
}

func TestExec_ForLoopTableBody_PrintsEveryIterationOnce(t *testing.T) {
	dir := writeFruitCSV(t)
	got := runShell(t, dir, `for n in 1 2 3 { open a.csv | take 1 }`)
	if c := strings.Count(got.stdout, "apple"); c != 3 {
		t.Fatalf("got %d tables, want 3: %q", c, got.stdout)
	}
	if got.result.Table == nil || got.result.Table.RowCount() != 1 {
		t.Fatalf("last iteration must stay the result value, got %v", got.result.Table)
	}
}

func TestExec_WhileLoopTableBody_PrintsEveryIterationOnce(t *testing.T) {
	dir := writeFruitCSV(t)
	for name, script := range map[string]string{
		"expression condition": `i=0; while $i < 3 { i=$((i + 1)); open a.csv | take 1 }`,
		"command condition":    `i=0; while test $i -lt 3 { i=$((i + 1)); open a.csv | take 1 }`,
	} {
		script := script
		t.Run(name, func(t *testing.T) {
			got := runShell(t, dir, script)
			if c := strings.Count(got.stdout, "apple"); c != 3 {
				t.Fatalf("got %d tables, want 3: %q", c, got.stdout)
			}
			if got.result.Table == nil {
				t.Fatalf("last iteration must stay the result value")
			}
		})
	}
}

func TestExec_WhileConditionWritesOutput_KeepsStatementOrder(t *testing.T) {
	dir := writeFruitCSV(t)
	got := runShell(t, dir, `i=0; fn more() { i=$((i + 1)); echo "cond$i"; test $i -lt 3 }; while more { open a.csv | take 1 }`)
	assertInOrder(t, got.stdout, []string{"cond1", "apple", "cond2", "apple", "cond3"})
	if c := strings.Count(got.stdout, "apple"); c != 2 {
		t.Fatalf("got %d tables, want 2: %q", c, got.stdout)
	}
}

func TestIf_CommandCondition_BranchesOnExitCode(t *testing.T) {
	cases := []struct {
		script string
		want   string
	}{
		{`fn chk() { return 1 }; if chk { echo yes } else { echo no }`, "no\n"},
		{`fn chk() { return 0 }; if chk { echo yes } else { echo no }`, "yes\n"},
		{`fn chk() { return 1 }; if ! chk { echo yes } else { echo no }`, "yes\n"},
		{`fn chk() { test $1 = -v }; if chk -v { echo yes } else { echo no }`, "yes\n"},
		{`fn chk() { echo ran; return 1 }; if chk -v { echo yes } else { echo no }`, "ran\nno\n"},
		{`fn a() { return 0 }; fn b() { return 1 }; if a && b { echo yes } else { echo no }`, "no\n"},
		{`n=0; fn more() { n=$((n + 1)); test $n -lt 3 }; while more { echo $n }`, "1\n2\n"},
	}
	for _, tc := range cases {
		t.Run(tc.script, func(t *testing.T) {
			got := runShell(t, "", tc.script)
			if got.stdout != tc.want {
				t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, tc.want, got.stderr, got.result.Err)
			}
		})
	}
}

func TestIf_TableProducingCondition_ConsumesTable(t *testing.T) {
	dir := writeFruitCSV(t)
	got := runShell(t, dir, `if open a.csv | where v > 1 { echo yes }`)
	if got.stdout != "yes\n" {
		t.Fatalf("got %q (stderr=%q err=%v)", got.stdout, got.stderr, got.result.Err)
	}
}

func TestIf_FailingCondition_ReportsErrorAndTakesElse(t *testing.T) {
	got := runShell(t, "", `if open missing.csv { echo yes } else { echo no }`)
	if got.stdout != "no\n" || !strings.Contains(got.stderr, "missing.csv") {
		t.Fatalf("stdout=%q stderr=%q", got.stdout, got.stderr)
	}
}

func TestIf_ExpressionCondition_EvaluatesExpression(t *testing.T) {
	cases := []struct {
		script string
		want   string
	}{
		{`if true { echo yes } else { echo no }`, "yes\n"},
		{`if false { echo yes } else { echo no }`, "no\n"},
		{`x=5; if x == 5 { echo yes } else { echo no }`, "yes\n"},
		{`x=5; if $x > 7 { echo yes } else { echo no }`, "no\n"},
		{`x=5; if x - 5 == 0 { echo yes } else { echo no }`, "yes\n"},
		{`x=5; if x%2 == 1 { echo yes } else { echo no }`, "yes\n"},
		{`if (1 > 2) { echo yes } else { echo no }`, "no\n"},
		{`if len("abc") == 3 { echo yes } else { echo no }`, "yes\n"},
		{`x=abc; if x contains "b" { echo yes } else { echo no }`, "yes\n"},
		{`if not false { echo yes } else { echo no }`, "yes\n"},
		{`x=0; if ! $x { echo yes } else { echo no }`, "yes\n"},
	}
	for _, tc := range cases {
		t.Run(tc.script, func(t *testing.T) {
			got := runShell(t, "", tc.script)
			if got.stdout != tc.want {
				t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, tc.want, got.stderr, got.result.Err)
			}
		})
	}
}

func TestTry_BodySucceeds_ForwardsStderr(t *testing.T) {
	got := runShell(t, "", `try { sh -c 'echo warn >&2'; echo ok } catch e { echo "caught $e" }`)
	if got.stdout != "ok\n" || got.stderr != "warn\n" {
		t.Fatalf("stdout=%q stderr=%q", got.stdout, got.stderr)
	}
}

func TestTry_BodyFailsWithCatchVariable_StoresStderrInVariable(t *testing.T) {
	got := runShell(t, "", `try { sh -c 'echo broken >&2; exit 3' } catch e { echo "caught:$e" }`)
	if got.stdout != "caught:broken\n" || got.stderr != "" {
		t.Fatalf("stdout=%q stderr=%q", got.stdout, got.stderr)
	}
}

func TestTry_BodyFailsWithErrorAfterStderr_StoresBothInVariable(t *testing.T) {
	got := runShell(t, "", `try { sh -c 'echo first >&2'; open missing.csv } catch e { echo "caught:$e" }`)
	if !strings.Contains(got.stdout, "first") || !strings.Contains(got.stdout, "missing.csv") {
		t.Fatalf("stdout=%q stderr=%q", got.stdout, got.stderr)
	}
}

func TestTry_BodyFailsWithoutCatchVariable_WritesStderr(t *testing.T) {
	got := runShell(t, "", `try { sh -c 'echo broken >&2; exit 3' } catch { echo caught }`)
	if got.stdout != "caught\n" || got.stderr != "broken\n" {
		t.Fatalf("stdout=%q stderr=%q", got.stdout, got.stderr)
	}
}
