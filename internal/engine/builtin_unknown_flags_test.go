package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBuiltinFlags_Unknown_ExitsTwoNamingTheFlag(t *testing.T) {
	installOnly(t, nil)
	dir := t.TempDir()
	writeFixture(t, dir, "a.csv", "k,v\n1,2\n")
	for _, tc := range []struct{ line, flag string }{
		{`ls -z`, "-z"},
		{`ls -laz`, "-z"},
		{`ls . -z`, "-z"},
		{`du -z .`, "-z"},
		{`du . -z`, "-z"},
		{`du -ds 1`, "-ds"},
		{`df -T`, "-T"},
		{`df . -i`, "-i"},
		{`open a.csv | transpose -x`, "-x"},
		{`open a.csv | drop k -x`, "-x"},
		{`open a.csv | join a.csv on k --outer`, "--outer"},
		{`open a.csv | to-json --pretty`, "--pretty"},
		{`open a.csv | write out.csv --append`, "--append"},
		{`nodes add n host:1 --bad`, "--bad"},
		{`nodes remove --bad n`, "--bad"},
		{`hook list --bad`, "--bad"},
		{`hook add --once chpwd x`, "--once"},
		{`secret list --bad`, "--bad"},
		{`secret set -x K v`, "-x"},
		{`abbr -a gs git`, "-a"},
		{`complete -W words cmd`, "-W"},
		{`history -c`, "-c"},
		{`command -p ls`, "-p"},
		{`pwd -P`, "-P"},
		{`exit --now`, "--now"},
	} {
		run := runLine(dir, tc.line)
		if message := run.message(); run.code != 2 || !strings.Contains(message, tc.flag) {
			t.Errorf("%s: code=%d message=%q, want code 2 naming %s", tc.line, run.code, message, tc.flag)
		}
	}
}

func TestWriters_UnknownFlag_CreatesNoFile(t *testing.T) {
	installOnly(t, nil)
	for _, line := range []string{`echo x | tee -a log`, `echo x | write --append log`} {
		dir := t.TempDir()
		run := runLine(dir, line)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if run.code != 2 || len(entries) != 0 {
			t.Errorf("%s: code=%d created %d files", line, run.code, len(entries))
		}
	}
}

func TestFileListing_CombinedShortFlags_AreInterpreted(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, ".hidden", "x")
	cases := []struct {
		line   string
		column string
		want   []string
	}{
		{`ls -la`, "name", []string{".hidden", "sub"}},
		{`ls -lh`, "name", []string{"sub"}},
		{`ls -1`, "name", []string{"sub"}},
		{`ls -1a .`, "name", []string{".hidden", "sub"}},
		{`ls -lahR`, "name", []string{".hidden", "sub", "deep"}},
		{`du -sh`, "depth", []string{"0"}},
		{`du -xs .`, "depth", []string{"0"}},
		{`du -hd 1 | sort depth`, "depth", []string{"0", "1"}},
	}
	for _, tc := range cases {
		run := runLine(dir, tc.line)
		if got := columnStrings(run.table, tc.column); run.err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %s = %q err=%v, want %q", tc.line, tc.column, got, run.err, tc.want)
		}
	}
	if run := runLine(dir, `df -h .`); run.err != nil || run.table.RowCount() != 1 {
		t.Errorf("df -h . : err=%v, want one filesystem", run.err)
	}
}

func TestBuiltinFlags_AfterDoubleDash_AreOperands(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "-l"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(dir, "-l"), "inside", "x")
	run := runLine(dir, `ls -- -l`)
	if got := columnStrings(run.table, "name"); !reflect.DeepEqual(got, []string{"inside"}) {
		t.Errorf("ls -- -l: names = %q err=%v", got, run.err)
	}
	if run := runLine(dir, `du -s -- -l`); run.err != nil || run.table.RowCount() != 1 {
		t.Errorf("du -s -- -l: err=%v", run.err)
	}
	if run := runLine(dir, `cd -- -l; pwd`); !strings.HasSuffix(strings.TrimSpace(run.stdout), "/-l") {
		t.Errorf("cd -- -l: pwd = %q stderr=%q", run.stdout, run.stderr)
	}
	run = runLine(dir, `echo x | write -- -out`)
	if _, err := os.Stat(filepath.Join(dir, "-out")); err != nil || run.code != 0 {
		t.Errorf("write -- -out: code=%d err=%v", run.code, err)
	}
}

func TestBuiltinFlags_NegativeNumber_IsAnOperand(t *testing.T) {
	if run := runLine(t.TempDir(), `fn f() { return -1 }; f; echo $?`); strings.TrimSpace(run.stdout) != "-1" {
		t.Errorf("return -1: stdout=%q stderr=%q", run.stdout, run.stderr)
	}
}
