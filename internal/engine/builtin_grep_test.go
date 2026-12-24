package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func grepDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFixture(t, dir, "a.txt", "foo one\nbar two\nFOO three\na.b\naxb\n")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(dir, "sub"), "b.txt", "foo nested\n")
	return dir
}

func requireExternalGrep(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("grep"); err != nil {
		t.Skip("external grep not installed")
	}
}

func TestGrep_FileWithSupportedFlags_ReturnsMatchingLines(t *testing.T) {
	dir := grepDir(t)
	cases := []struct {
		line string
		want []string
	}{
		{`grep foo a.txt`, []string{"foo one"}},
		{`grep -v foo a.txt`, []string{"bar two", "FOO three", "a.b", "axb"}},
		{`grep -vi foo a.txt`, []string{"bar two", "a.b", "axb"}},
		{`grep -i foo a.txt`, []string{"foo one", "FOO three"}},
		{`grep -F a.b a.txt`, []string{"a.b"}},
		{`grep -E "a.b" a.txt`, []string{"a.b", "axb"}},
		{`grep -Fv a.b a.txt`, []string{"foo one", "bar two", "FOO three", "axb"}},
		{`grep -n foo a.txt`, []string{"foo one"}},
		{`grep -r foo .`, []string{"foo one", "foo nested"}},
		{`grep -r foo`, []string{"foo one", "foo nested"}},
		{`grep --max 1 -v foo a.txt`, []string{"bar two"}},
		{`grep -- -v a.txt`, []string{}},
	}
	for _, tc := range cases {
		run := runLine(dir, tc.line)
		if run.err != nil {
			t.Errorf("%s: %v", tc.line, run.err)
			continue
		}
		if got := columnStrings(run.table, "line"); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: lines = %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestGrep_FileWithoutMatch_ExitsOne(t *testing.T) {
	dir := grepDir(t)
	for _, tc := range []struct {
		line string
		want int
	}{
		{`grep nothing a.txt`, 1},
		{`grep -v "" a.txt`, 1},
		{`grep -r nothing`, 1},
		{`grep foo a.txt`, 0},
	} {
		if run := runLine(dir, tc.line); run.code != tc.want || run.err != nil {
			t.Errorf("%s: code=%d err=%v, want code %d", tc.line, run.code, run.err, tc.want)
		}
	}
	run := runLine(dir, `if grep nothing a.txt { echo found } else { echo missing }`)
	if strings.TrimSpace(run.stdout) != "missing" {
		t.Errorf("if grep without a match: stdout=%q", run.stdout)
	}
}

func TestGrep_FileWithOtherFlag_RunsExternalGrep(t *testing.T) {
	requireExternalGrep(t)
	run := runLine(grepDir(t), `grep -c foo a.txt`)
	if run.err != nil || run.code != 0 || strings.TrimSpace(run.stdout) != "1" {
		t.Fatalf("grep -c: stdout=%q code=%d err=%v, want external count 1", run.stdout, run.code, run.err)
	}
}

func TestGrep_OtherFlagInReadOnlyScope_Fails(t *testing.T) {
	dir := grepDir(t)
	for _, line := range []string{
		`sandbox --ro { grep -c foo a.txt }`,
		`sandbox --ro { echo foo | grep -c foo }`,
	} {
		run := runLine(dir, line)
		if run.err == nil || run.code == 0 || !strings.Contains(run.err.Error(), "sandbox --ro") {
			t.Errorf("%s: code=%d err=%v, want a read-only error", line, run.code, run.err)
		}
	}
	run := runLine(dir, `sandbox --ro { grep -v foo a.txt }`)
	if run.err != nil || len(columnStrings(run.table, "line")) != 4 {
		t.Errorf("supported flag in read-only scope: err=%v table=%v", run.err, run.table)
	}
}

func TestGrep_PipedTextWithLineNumbers_PrefixesEachLine(t *testing.T) {
	run := runLine(t.TempDir(), `echo "a\nb\nab" | grep -n a`)
	if run.stdout != "1:a\n3:ab\n" {
		t.Fatalf("stdout = %q, want numbered lines", run.stdout)
	}
}

func TestGrep_PipedTable_FiltersRows(t *testing.T) {
	dir := grepDir(t)
	run := runLine(dir, `ls | select name | grep -v txt`)
	if got := columnStrings(run.table, "name"); !reflect.DeepEqual(got, []string{"sub"}) {
		t.Errorf("grep -v on a table: names = %q", got)
	}
	run = runLine(dir, `ls | select name | grep -n sub`)
	if got := columnStrings(run.table, "line_no"); !reflect.DeepEqual(got, []string{"2"}) {
		t.Errorf("grep -n on a table: line_no = %q", got)
	}
	run = runLine(dir, `grep foo a.txt | grep -n foo`)
	if run.err == nil {
		t.Errorf("grep -n on a table with line_no: want an error, got columns %q", tableColumnNames(run.table))
	}
}

func TestGrep_RecursiveWithoutPath_SearchesCurrentDirectory(t *testing.T) {
	dir := grepDir(t)
	for _, line := range []string{`grep -r nested`, `ls | grep -r nested`, `echo nested | grep -r nested`} {
		if got := columnStrings(runLine(dir, line).table, "line"); !reflect.DeepEqual(got, []string{"foo nested"}) {
			t.Errorf("%s: lines = %q, want the nested file", line, got)
		}
	}
}

func TestGrep_PipedTableWithOtherFlag_RunsExternalGrep(t *testing.T) {
	requireExternalGrep(t)
	run := runLine(grepDir(t), `ls | select name | grep -c txt`)
	if run.err != nil || strings.TrimSpace(run.stdout) != "1" {
		t.Fatalf("stdout=%q err=%v, want external count 1", run.stdout, run.err)
	}
}
