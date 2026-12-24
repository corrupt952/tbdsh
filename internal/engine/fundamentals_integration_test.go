package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newFundTestSession(t *testing.T) (*Session, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	s := NewSession(Options{
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
		Format: "table",
	})
	return s, &stdout, &stderr
}

func TestFundamentals_AnsiCQuoting(t *testing.T) {
	s, out, _ := newFundTestSession(t)
	res := s.Exec(context.Background(), `echo $'a\tb'`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("unexpected error: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "a\tb\n" {
		t.Fatalf("got %q, want %q", out.String(), "a\tb\n")
	}
}

func TestFundamentals_ParamExpansion(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"default_unset", `echo ${U:-fallback}`, "fallback\n"},
		{"assign_default", `echo ${U:=init}; echo $U`, "init\ninit\n"},
		{"alt_set", `U=hi; echo ${U:+present}`, "present\n"},
		{"alt_unset", `echo ${U:+present}`, "\n"},
		{"length", `U=hello; echo ${#U}`, "5\n"},
		{"trim_suffix_short", `F=app.tar.gz; echo ${F%.gz}`, "app.tar\n"},
		{"trim_suffix_long", `F=app.tar.gz; echo ${F%%.*}`, "app\n"},
		{"trim_prefix_short", `P=a/b/c.txt; echo ${P#*/}`, "b/c.txt\n"},
		{"trim_prefix_long", `P=a/b/c.txt; echo ${P##*/}`, "c.txt\n"},
		{"replace_first", `S=foo-foo-bar; echo ${S/foo/baz}`, "baz-foo-bar\n"},
		{"replace_all", `S=foo-foo-bar; echo ${S//foo/baz}`, "baz-baz-bar\n"},
		{"nested_var_rhs", `DEF=world; echo ${U:-$DEF}`, "world\n"},
		{"default_with_arith", `echo ${U:-$((2 + 3))}`, "5\n"},
		{"secret_hidden", `secret set TOK s3cr3t; echo ${TOK:-hidden}`, "hidden\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, out, errBuf := newFundTestSession(t)
			res := s.Exec(ctx, tc.src)
			if res.ExitCode != 0 || res.Err != nil {
				t.Fatalf("exec %q failed: code=%d err=%v stderr=%q", tc.src, res.ExitCode, res.Err, errBuf.String())
			}
			if out.String() != tc.want {
				t.Fatalf("exec %q got %q, want %q", tc.src, out.String(), tc.want)
			}
		})
	}
}

func TestFundamentals_Arithmetic(t *testing.T) {
	ctx := context.Background()
	s, out, _ := newFundTestSession(t)
	res := s.Exec(ctx, `X=6; echo $((X * 7 + 1))`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("arith failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "43\n" {
		t.Fatalf("got %q, want %q", out.String(), "43\n")
	}

	res = s.Exec(ctx, `echo $((10 / 0))`)
	if res.ExitCode == 0 && res.Err == nil {
		t.Fatalf("expected error on divide by zero, got exit=0")
	}
}

func TestFundamentals_BraceRanges(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		src  string
		want string
	}{
		{`echo {1..5}`, "1 2 3 4 5\n"},
		{`echo {5..1}`, "5 4 3 2 1\n"},
		{`echo {01..03}`, "01 02 03\n"},
		{`echo {1..10..2}`, "1 3 5 7 9\n"},
		{`echo {a..c}`, "a b c\n"},
		{`echo {e..a}`, "e d c b a\n"},
		{`echo file_{a,b,c}.go`, "file_a.go file_b.go file_c.go\n"},
		{`echo {1..100000}`, "{1..100000}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			s, out, _ := newFundTestSession(t)
			res := s.Exec(ctx, tc.src)
			if res.ExitCode != 0 || res.Err != nil {
				t.Fatalf("exec %q failed: code=%d err=%v", tc.src, res.ExitCode, res.Err)
			}
			if out.String() != tc.want {
				t.Fatalf("exec %q got %q, want %q", tc.src, out.String(), tc.want)
			}
		})
	}
}

func TestFundamentals_Redirects(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	s, out, errBuf := newFundTestSession(t)
	res := s.Exec(ctx, `sh -c 'echo out; echo err >&2' 2>&1 | sort`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("2>&1 | sort failed: code=%d err=%v stderr=%q", res.ExitCode, res.Err, errBuf.String())
	}
	if out.String() != "err\nout\n" {
		t.Fatalf("2>&1 | sort got %q, want %q", out.String(), "err\nout\n")
	}

	s, out, errBuf = newFundTestSession(t)
	res = s.Exec(ctx, `echo oops >&2`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf(">&2 failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "" || errBuf.String() != "oops\n" {
		t.Fatalf(">&2 got out=%q err=%q, want out=\"\" err=\"oops\\n\"", out.String(), errBuf.String())
	}

	s, out, errBuf = newFundTestSession(t)
	res = s.Exec(ctx, `echo oops1 1>&2`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("1>&2 failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "" || errBuf.String() != "oops1\n" {
		t.Fatalf("1>&2 got out=%q err=%q, want out=\"\" err=\"oops1\\n\"", out.String(), errBuf.String())
	}

	logFile := filepath.Join(dir, "all.log")
	if err := os.WriteFile(logFile, []byte("header\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, _, _ = newFundTestSession(t)
	res = s.Exec(ctx, `sh -c 'echo line1; echo line2 >&2' &>> `+logFile)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("&>> failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.HasPrefix(got, "header\n") || !strings.Contains(got, "line1\n") || !strings.Contains(got, "line2\n") {
		t.Fatalf("&>> file content = %q", got)
	}
}

func TestFundamentals_PipelineNegation(t *testing.T) {
	ctx := context.Background()
	s, out, _ := newFundTestSession(t)
	res := s.Exec(ctx, `! false && echo ok`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("! false && echo ok failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "ok\n" {
		t.Fatalf("got %q, want %q", out.String(), "ok\n")
	}

	s, out, _ = newFundTestSession(t)
	res = s.Exec(ctx, `! true`)
	if res.ExitCode != 1 {
		t.Fatalf("! true got exit=%d, want 1", res.ExitCode)
	}
	_ = out
}

func TestFundamentals_DoubleBracketAndCommand(t *testing.T) {
	ctx := context.Background()
	s, out, _ := newFundTestSession(t)
	res := s.Exec(ctx, `[[ a.txt == *.txt ]] && echo match`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("[[ ]] failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "match\n" {
		t.Fatalf("got %q, want %q", out.String(), "match\n")
	}

	s, out, _ = newFundTestSession(t)
	res = s.Exec(ctx, `command -v sh`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("command -v sh failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if !strings.Contains(out.String(), "sh") {
		t.Fatalf("command -v sh got %q", out.String())
	}

	s, out, _ = newFundTestSession(t)
	res = s.Exec(ctx, `fn echo(x) { true }; command echo real`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("command echo bypass failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if strings.TrimSpace(out.String()) != "real" {
		t.Fatalf("command echo got %q, want %q", out.String(), "real")
	}
}

func TestFundamentals_LoopsBreakContinue(t *testing.T) {
	ctx := context.Background()

	s, out, errBuf := newFundTestSession(t)
	res := s.Exec(ctx, `for x in 1 2 3 4 5 { if test $x -eq 2 { continue }; if test $x -eq 4 { break }; echo $x }`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("for loop failed: code=%d err=%v stderr=%q", res.ExitCode, res.Err, errBuf.String())
	}
	if out.String() != "1\n3\n" {
		t.Fatalf("for loop got %q, want %q", out.String(), "1\n3\n")
	}

	s, out, errBuf = newFundTestSession(t)
	res = s.Exec(ctx, `i=0; while test $i -lt 3 { echo $i; i=$((i + 1)) }`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("while loop failed: code=%d err=%v stderr=%q", res.ExitCode, res.Err, errBuf.String())
	}
	if out.String() != "0\n1\n2\n" {
		t.Fatalf("while loop got %q, want %q", out.String(), "0\n1\n2\n")
	}
}

func TestFundamentals_LocalAndReturn(t *testing.T) {
	ctx := context.Background()
	s, out, _ := newFundTestSession(t)
	res := s.Exec(ctx, `V=outer; fn f() { local V=inner; echo $V; return 7 }; f; echo $? $V`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("fn/local/return failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "inner\n7 outer\n" {
		t.Fatalf("got %q, want %q", out.String(), "inner\n7 outer\n")
	}

	s, _, _ = newFundTestSession(t)
	res = s.Exec(ctx, `local X=1`)
	if res.ExitCode == 0 && res.Err == nil {
		t.Fatalf("expected error for local outside function")
	}
}

func TestFundamentals_DotSource(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	script := filepath.Join(dir, "s.rsh")
	if err := os.WriteFile(script, []byte("GREETING=hello_dot\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, out, _ := newFundTestSession(t)
	res := s.Exec(ctx, "cd "+dir+"; . ./s.rsh; echo $GREETING")
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("dot source failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "hello_dot\n" {
		t.Fatalf("got %q, want %q", out.String(), "hello_dot\n")
	}
}

func TestFundamentals_GrepAndSortInterop(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unsorted := filepath.Join(dir, "unsorted.txt")
	if err := os.WriteFile(unsorted, []byte("cherry\napple\nbanana\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, _, _ := newFundTestSession(t)
	tbl, code, err := s.EvalString(ctx, "cd "+dir+"; ls | select name | grep a.txt")
	if code != 0 || err != nil {
		t.Fatalf("ls | select name | grep a.txt failed: code=%d err=%v", code, err)
	}
	if tbl == nil || tbl.RowCount() != 1 || tbl.Cols[0].StrAt(0) != "a.txt" {
		t.Fatalf("unexpected grep table result: %+v", tbl)
	}

	s, out, _ := newFundTestSession(t)
	res := s.Exec(ctx, `printf "a\nb\n" | grep a`)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("stdin grep failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "a\n" {
		t.Fatalf("stdin grep got %q, want %q", out.String(), "a\n")
	}

	s, out, _ = newFundTestSession(t)
	res = s.Exec(ctx, "sort "+unsorted)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("sort file failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "apple\nbanana\ncherry\n" {
		t.Fatalf("sort file got %q, want %q", out.String(), "apple\nbanana\ncherry\n")
	}
}

func runFund(t *testing.T, script string) (string, string, int, error) {
	t.Helper()
	sess, out, errBuf := newFundTestSession(t)
	res := sess.Exec(context.Background(), script)
	return out.String(), errBuf.String(), res.ExitCode, res.Err
}

func TestExpandBraces_OversizedExpansion_StaysLiteral(t *testing.T) {
	out := expandBraces("{-9223372036854775808..9223372036854775807}")
	if len(out) != 1 || out[0] != "{-9223372036854775808..9223372036854775807}" {
		t.Fatalf("overflow range: got %v", out)
	}
	bomb := "{1..100}{1..100}{1..100}{1..100}"
	out = expandBraces(bomb)
	if len(out) != 1 || out[0] != bomb {
		t.Fatalf("brace bomb should return literal, got len=%d", len(out))
	}
}

func TestFor_BraceRange_IteratesOverEachNumber(t *testing.T) {
	out, _, code, err := runFund(t, `for x in {1..4} { echo $x }`)
	if err != nil || code != 0 || strings.TrimSpace(out) != "1\n2\n3\n4" {
		t.Fatalf("for brace range: got (%q, code=%d, err=%v)", out, code, err)
	}
}

func TestExport_NameOfShellVariable_ReachesChildProcesses(t *testing.T) {
	out, _, code, err := runFund(t, `FOO=hello; export FOO; sh -c 'echo $FOO'`)
	if err != nil || code != 0 || strings.TrimSpace(out) != "hello" {
		t.Fatalf("bare export FOO: got (%q, code=%d, err=%v)", out, code, err)
	}
}

func TestPipeline_TableWithMergedStderr_StaysTable(t *testing.T) {
	out, _, code, err := runFund(t, `ls 2>&1 | select name | take 1`)
	if err != nil || code != 0 || strings.TrimSpace(out) == "" {
		t.Fatalf("ls 2>&1 | select name: got (%q, code=%d, err=%v)", out, code, err)
	}
}

func TestExit_InsideFunction_LeavesTheScript(t *testing.T) {
	out, _, code, err := runFund(t, `fn die { exit 42 }; die; echo AFTER`)
	if code != 42 || strings.Contains(out, "AFTER") {
		t.Fatalf("exit in func: got (%q, code=%d, err=%v)", out, code, err)
	}
}

func TestGrep_CountFlagOnPipedText_CountsMatchingLines(t *testing.T) {
	out, _, code, err := runFund(t, `printf "a\nb\na\n" | grep -c a`)
	if err != nil || code != 0 || strings.TrimSpace(out) != "2" {
		t.Fatalf("grep -c delegation: got (%q, code=%d, err=%v)", out, code, err)
	}
}

func TestUnalias_DefinedAlias_IsForgotten(t *testing.T) {
	out, _, code, err := runFund(t, `alias hi="echo hello"; unalias hi; hi`)
	if code != 127 {
		t.Fatalf("unalias: got (%q, code=%d, err=%v)", out, code, err)
	}
}

func TestShift_InsideFunction_DropsTheFirstArgument(t *testing.T) {
	out, _, code, err := runFund(t, `fn f { shift; echo $1 }; f one two three`)
	if err != nil || code != 0 || strings.TrimSpace(out) != "two" {
		t.Fatalf("shift in func: got (%q, code=%d, err=%v)", out, code, err)
	}
}
