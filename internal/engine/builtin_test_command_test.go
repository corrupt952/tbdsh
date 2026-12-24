package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testCommandDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFixture(t, dir, "full", "data\n")
	writeFixture(t, dir, "empty", "")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTestCommand_Expression_ReturnsTruthAsExitCode(t *testing.T) {
	dir := testCommandDir(t)
	cases := []struct {
		line string
		want int
	}{
		{`[ ! -f /no/such ]`, 0},
		{`[ ! -f full ]`, 1},
		{`test ! -f /no/such`, 0},
		{`[ -s full ]`, 0},
		{`[ -s empty ]`, 1},
		{`[ -r full ]`, 0},
		{`[ -x full ]`, 1},
		{`[ -x sub ]`, 0},
		{`[ -L full ]`, 1},
		{`[ -f full -a -d sub ]`, 0},
		{`[ -f full -a -f sub ]`, 1},
		{`[ -f sub -o -d sub ]`, 0},
		{`[ a = b -o c = d ]`, 1},
		{`[ a = b -a c = d -o e = e ]`, 0},
		{`[ ! a = b ]`, 0},
		{`[ a = a -a ! -f /no/such ]`, 0},
		{`[ "(" -f full ")" ]`, 0},
		{`[ ! "(" -f full -o -f /no/such ")" ]`, 1},
		{`[ x -a "" ]`, 1},
		{`[ x -o "" ]`, 0},
		{`[ ]`, 1},
		{`[ "" ]`, 1},
		{`[ -f ]`, 0},
		{`[ ! ]`, 0},
		{`[ ! "" ]`, 0},
		{`[ "!" = "!" ]`, 0},
		{`[ -n = -n ]`, 0},
		{`[ abc = "a*" ]`, 1},
		{`[[ abc == a* ]]`, 0},
		{`[ 3 -gt 2 ]`, 0},
	}
	for _, tc := range cases {
		run := runLine(dir, tc.line)
		if run.code != tc.want || run.err != nil || run.stderr != "" {
			t.Errorf("%s: code=%d stderr=%q err=%v, want code %d", tc.line, run.code, run.stderr, run.err, tc.want)
		}
	}
}

func TestTestCommand_UninterpretableExpression_ExitsTwoWithMessage(t *testing.T) {
	dir := testCommandDir(t)
	for _, line := range []string{
		`[ -f full`,
		`[ -Q full ]`,
		`[ a b c ]`,
		`[ abc -eq 1 ]`,
		`[ a = a -a ]`,
		`[ "(" -f full -a x = x ]`,
		`test a =~ a`,
		`test -f full extra words here`,
		`[[ a == a`,
	} {
		run := runLine(dir, line)
		if run.code != 2 || strings.TrimSpace(run.stderr) == "" {
			t.Errorf("%s: code=%d stderr=%q, want code 2 with a message", line, run.code, run.stderr)
		}
	}
}
