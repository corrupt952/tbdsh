package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBuiltinOperands_MoreThanAccepted_FailsWithMessage(t *testing.T) {
	installOnly(t, nil)
	dir := t.TempDir()
	writeFixture(t, dir, "t.csv", "a\n1\n")
	writeFixture(t, dir, "s.tsh", "true\n")
	for _, line := range []string{
		"cd . .",
		"z - x",
		"pwd x",
		"pushd . .",
		"popd x",
		"dirs x",
		"last x",
		"history 5",
		"repl-mode vi emacs",
		"help cd",
		"env-rollback x",
		"jobs x",
		"shift 1 2",
		"open t.csv t.csv",
		"read t.csv t.csv",
		"lines t.csv t.csv",
		"from-csv t.csv t.csv",
		"from-yaml -n t.csv t.csv",
		"echo 'A  B' | from-table extra",
		"open t.csv | to-csv extra",
		"open t.csv | write out.csv extra",
		"open t.csv | tee out.csv extra",
		"ps extra",
		"ports extra",
		"abbr list x",
		"hook list x",
		"hook clear chpwd x",
		"nodes list x",
		"secret list x",
		"secret set A first second",
	} {
		run := runLine(dir, line)
		if run.code == 0 || !strings.Contains(run.message(), "too many arguments") {
			t.Errorf("%s: code=%d message=%q, want a too many arguments failure", line, run.code, run.message())
		}
		if strings.Contains(run.message()+run.stdout, "second") {
			t.Errorf("%s: message echoes the operand: %q", line, run.message())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "out.csv")); !os.IsNotExist(err) {
		t.Errorf("a rejected write created its file: %v", err)
	}
}

func TestSecretSet_ExtraOperand_StoresNothing(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newLineSession(t.TempDir(), &stdout, &stderr)
	s.Exec(context.Background(), "secret set TOKEN part1 part2")
	if names := s.secretNames(); len(names) != 0 {
		t.Fatalf("secretNames = %q, want none", names)
	}
}

func TestOperandLists_SeveralNames_AppliesAll(t *testing.T) {
	for line, want := range map[string]string{
		"secret set A 1; secret set B 2; secret set C 3; secret unset A B; secret list": "C=<redacted>\n",
		"nodes add a x; nodes add b y; nodes add c z; nodes rm a b; nodes list":         "c\tz\n",
		"complete a 1; complete b 2; complete c 3; complete -r a b; complete -l":        "c: 3\n",
		"abbr a one; abbr b two; abbr remove a b; echo done":                            "done\n",
	} {
		run := runLine(t.TempDir(), line)
		if run.code != 0 || run.stdout != want {
			t.Errorf("%s: code=%d stdout=%q message=%q, want %q", line, run.code, run.stdout, run.message(), want)
		}
	}
}

func TestDuAndDf_SeveralPaths_ReportsEach(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"first", "second"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range []string{"du -s first second", "df first second"} {
		run := runLine(dir, line)
		if run.err != nil || run.table == nil || run.table.RowCount() != 2 {
			t.Fatalf("%s: table=%v err=%v, want two rows", line, run.table, run.err)
		}
	}
	want := []string{filepath.Join(dir, "first"), filepath.Join(dir, "second")}
	if got := columnStrings(runLine(dir, "du -s first second").table, "path"); !reflect.DeepEqual(got, want) {
		t.Fatalf("du paths = %q, want %q", got, want)
	}
	if run := runLine(dir, "du first missing"); run.code != 1 {
		t.Fatalf("du with a missing path: code=%d message=%q", run.code, run.message())
	}
}

func TestExitAndReturn_NonNumericStatus_FailsWithStatusTwo(t *testing.T) {
	for _, line := range []string{"exit x", "fn f() { return x }; f"} {
		run := runLine(t.TempDir(), line)
		if run.code != 2 || !strings.Contains(run.message(), `numeric argument required, got "x"`) {
			t.Errorf("%s: code=%d message=%q", line, run.code, run.message())
		}
	}
}

func TestExit_TooManyArguments_DoesNotExit(t *testing.T) {
	run := runLine(t.TempDir(), "exit 1 2; echo still here")
	if run.stdout != "still here\n" || !strings.Contains(run.stderr, "exit: too many arguments") {
		t.Fatalf("stdout=%q stderr=%q", run.stdout, run.stderr)
	}
}

func TestSource_Arguments_BecomePositionalParametersUntilTheFileEnds(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "s.tsh", "echo \"$# $1 $2\"\n")
	var stdout, stderr bytes.Buffer
	s := newLineSession(dir, &stdout, &stderr)
	s.posArgs = []string{"outer"}
	for _, line := range []string{"source s.tsh a b", "echo $# $1", ". s.tsh", "echo $# $1"} {
		if res := s.Exec(context.Background(), line); res.ExitCode != 0 {
			t.Fatalf("%s: code=%d stderr=%q err=%v", line, res.ExitCode, stderr.String(), res.Err)
		}
	}
	if want := "2 a b\n1 outer\n1 outer \n1 outer\n"; stdout.String() != want {
		t.Fatalf("stdout=%q, want %q", stdout.String(), want)
	}
}

func TestLoopControl_Levels_AreRejectedAndDoNotLeaveTheLoop(t *testing.T) {
	for _, control := range []string{"break 2", "continue x"} {
		run := runLine(t.TempDir(), "for i in 1 2 { "+control+"; echo after $i }")
		if run.stdout != "after 1\nafter 2\n" || !strings.Contains(run.stderr, "loop levels are not supported") {
			t.Errorf("%s: stdout=%q stderr=%q", control, run.stdout, run.stderr)
		}
	}
	if run := runLine(t.TempDir(), "for i in 1 2 { break 1; echo never }; echo done"); run.stdout != "done\n" {
		t.Errorf("break 1: stdout=%q stderr=%q", run.stdout, run.stderr)
	}
}

func TestCommandNameLookup_NoNames_Fails(t *testing.T) {
	for _, line := range []string{"which", "type", "command -v", "command -V"} {
		if run := runLine(t.TempDir(), line); run.code != 1 {
			t.Errorf("%s: code=%d, want 1", line, run.code)
		}
	}
}

func TestAlias_Name_PrintsThatAlias(t *testing.T) {
	run := runLine(t.TempDir(), "alias ll='ls -l'; alias lx='ls -x'; alias ll")
	if run.code != 0 || run.stdout != "ll='ls -l'\n" {
		t.Fatalf("code=%d stdout=%q", run.code, run.stdout)
	}
	if run := runLine(t.TempDir(), "alias nope"); run.code != 1 {
		t.Fatalf("alias nope: code=%d stdout=%q", run.code, run.stdout)
	}
}

func TestSandbox_WithoutBlock_ExplainsTheSyntax(t *testing.T) {
	run := runLine(t.TempDir(), "sandbox --ro")
	if run.code != 1 || !strings.Contains(run.message(), "expected --ro { ... }") {
		t.Fatalf("code=%d message=%q", run.code, run.message())
	}
}
