package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExec_SyntaxErrorAfterStatements_RunsPrecedingStatementsOnly(t *testing.T) {
	got := runShell(t, "", "echo before\nfoo ) bar\necho after")
	if got.stdout != "before\n" || got.result.ExitCode != 2 || got.result.Err == nil {
		t.Fatalf("stdout=%q code=%d err=%v", got.stdout, got.result.ExitCode, got.result.Err)
	}
}

func TestExec_LeavingStatementInList_SkipsRemainingList(t *testing.T) {
	cases := map[string]int{
		`exit 3 || echo unreachable`:                  3,
		`fn f() { return 4 || echo unreachable }; f`:  4,
		`fn f() { exit 5 || echo unreachable }; f; 1`: 5,
	}
	for script, code := range cases {
		got := runShell(t, "", script)
		if got.stdout != "" || got.result.ExitCode != code {
			t.Errorf("%q: stdout=%q code=%d, want code %d", script, got.stdout, got.result.ExitCode, code)
		}
	}
}

func TestTry_LoopControlInBody_ControlsLoop(t *testing.T) {
	got := runShell(t, "", `for x in 1 2 3 { try { if $x == 2 { break } } catch { echo caught }; echo $x }`)
	if got.stdout != "1\n" {
		t.Fatalf("got %q", got.stdout)
	}
}

func TestRedirect_TableProducingCommand_WritesTableToFile(t *testing.T) {
	cases := map[string]string{
		"builtin":        `open a.csv > out.txt`,
		"raw arguments":  `open a.csv | where v > 0 >> out.txt`,
		"function":       `fn f() { open a.csv }; f > out.txt`,
		"table variable": `let t = open a.csv; $t > out.txt`,
	}
	for name, script := range cases {
		script := script
		t.Run(name, func(t *testing.T) {
			dir := writeFruitCSV(t)
			got := runShell(t, dir, script)
			if got.stdout != "" || got.result.Table != nil {
				t.Fatalf("stdout=%q table=%v", got.stdout, got.result.Table)
			}
			data, err := os.ReadFile(filepath.Join(dir, "out.txt"))
			if err != nil {
				t.Fatal(err)
			}
			assertInOrder(t, string(data), []string{"apple", "banana"})
		})
	}
}

func TestRedirect_WithoutCommand_CreatesFile(t *testing.T) {
	dir := t.TempDir()
	got := runShell(t, dir, `> empty.txt`)
	if info, err := os.Stat(filepath.Join(dir, "empty.txt")); err != nil || info.Size() != 0 || got.result.Err != nil {
		t.Fatalf("err=%v result=%+v", err, got.result)
	}
}

func TestRedirect_TargetReadBySubstitution_ExpandsBeforeTruncating(t *testing.T) {
	dir := t.TempDir()
	got := runShell(t, dir, `echo old > f.txt; echo "$(cat f.txt) new" > f.txt; cat f.txt`)
	if got.stdout != "old new\n" {
		t.Fatalf("got %q (stderr=%q)", got.stdout, got.stderr)
	}
}

func TestRawArgs_InsideBlocks_KeepComparisonOperators(t *testing.T) {
	dir := writeFruitCSV(t)
	for _, script := range []string{
		`if true { open a.csv | where v > 1 | to-csv }`,
		`fn f() { open a.csv | where v > 1 | to-csv }; f`,
		`for x in 1 { open a.csv | where v > 1 | to-csv }`,
		`try { open a.csv | where v > 1 | to-csv } catch { echo failed }`,
	} {
		got := runShell(t, dir, script)
		if got.stdout != "name,v\nbanana,2\n" {
			t.Errorf("%q: got %q (stderr=%q err=%v)", script, got.stdout, got.stderr, got.result.Err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "1")); err == nil {
		t.Errorf("'>' in an expression created a file")
	}
}

func TestFunction_TableInput_ArrivesAsText(t *testing.T) {
	dir := writeFruitCSV(t)
	got := runShell(t, dir, `fn f() { cat }; open a.csv | f`)
	if got.stdout != "name\tv\napple\t1\nbanana\t2\n" {
		t.Fatalf("got %q (stderr=%q err=%v)", got.stdout, got.stderr, got.result.Err)
	}
}

func TestAlias_PipelineValue_RunsEveryStage(t *testing.T) {
	dir := writeFruitCSV(t)
	cases := []struct {
		script string
		want   string
	}{
		{`alias shout='printf "a\nb\n" | tr a-z'; shout A-Z`, "A\nB\n"},
		{`alias big='where v >'; open a.csv | big 1 | to-csv`, "name,v\nbanana,2\n"},
		{`alias say='printf "%s\n"'; say "a b" c`, "a b\nc\n"},
	}
	for _, tc := range cases {
		got := runShell(t, dir, tc.script)
		if got.stdout != tc.want {
			t.Errorf("%q: got %q, want %q (stderr=%q err=%v)", tc.script, got.stdout, tc.want, got.stderr, got.result.Err)
		}
	}
}

func TestAlias_SeveralStatements_Fails(t *testing.T) {
	got := runShell(t, "", `alias two='echo a; echo b'; two`)
	if got.stdout != "" || got.result.Err == nil || !strings.Contains(got.result.Err.Error(), "alias two") {
		t.Fatalf("stdout=%q err=%v", got.stdout, got.result.Err)
	}
}

func TestExpandWords_BraceAlternatives_KeepQuotingAndExpansion(t *testing.T) {
	got := runShell(t, "", `A="1 2"; printf "<%s>" {$A,'c,d'} x{1..3}y "q"{e,f}; echo ""`)
	if want := "<1 2><c,d><x1y><x2y><x3y><qe><qf>\n"; got.stdout != want {
		t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, want, got.stderr, got.result.Err)
	}
}

func TestParameterDefault_QuotedWord_RemovesQuotes(t *testing.T) {
	got := runShell(t, "", `echo ${u:-"a  b"} "${u:-it's}" ${u:-$((1 + 1))}`)
	if got.stdout != "a  b it's 2\n" {
		t.Fatalf("got %q (err=%v)", got.stdout, got.result.Err)
	}
}

func TestParameterDefault_FailingWord_ReportsError(t *testing.T) {
	got := runShell(t, "", `echo ${u:-$((1 / 0))}`)
	if got.result.Err == nil || got.stdout != "" {
		t.Fatalf("stdout=%q err=%v", got.stdout, got.result.Err)
	}
}

func TestCondition_PositionalParameter_UsesArgument(t *testing.T) {
	got := runShell(t, "", `fn f() { if $1 == "a" { echo first } else { echo other } }; f a; f b`)
	if got.stdout != "first\nother\n" {
		t.Fatalf("got %q", got.stdout)
	}
}
