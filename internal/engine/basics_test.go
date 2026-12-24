package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandSubstitution_IsolatesSubshellStateAndPreservesExitCode(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	got := runShell(t, dir, `v=outer; x=$(v=inner; cd sub; echo "$v"); echo "$v:$x"; test "$(pwd)" = "`+dir+`" && echo same`)
	if got.stdout != "outer:inner\nsame\n" || got.result.ExitCode != 0 {
		t.Fatalf("isolation: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}

	got = runShell(t, dir, `x=$(exit 5); echo "after:$?"`)
	if got.stdout != "after:5\n" || got.result.ExitCode != 0 {
		t.Fatalf("exit isolation: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}

	got = runShell(t, dir, `x=$(sh -c "echo val; exit 7"); echo "$x:$?"`)
	if got.stdout != "val:7\n" || got.result.ExitCode != 0 {
		t.Fatalf("assign exit code: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}

	got = runShell(t, dir, `x=$(sh -c "echo hi; exit 1") && echo bad || echo "good:$x"`)
	if got.stdout != "good:hi\n" || got.result.ExitCode != 0 {
		t.Fatalf("assign list: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}
}

func TestGlob_SkipsHiddenFilesUnlessPatternStartsWithDot(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"a.txt", "b.txt", ".hidden.txt", "sub/c.txt", "sub/.secret.txt", ".git/config"} {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		cmd  string
		want string
	}{
		{`echo *.txt`, "a.txt b.txt\n"},
		{`echo .*.txt`, ".hidden.txt\n"},
		{`echo ./*.txt`, "a.txt b.txt\n"},
		{`echo sub/*.txt`, "sub/c.txt\n"},
		{`echo sub/.*.txt`, "sub/.secret.txt\n"},
		{`echo **/*.txt`, "a.txt b.txt sub/c.txt\n"},
		{`echo **/.secret.txt`, "sub/.secret.txt\n"},
	}
	for _, tc := range cases {
		got := runShell(t, dir, tc.cmd)
		if got.stdout != tc.want || got.result.ExitCode != 0 {
			t.Errorf("%s: stdout=%q stderr=%q code=%d, want %q", tc.cmd, got.stdout, got.stderr, got.result.ExitCode, tc.want)
		}
	}
}

func TestSource_ReturnLeavesOnlySourcedFile(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "lib.rsh")
	if err := os.WriteFile(script, []byte("echo inside\nreturn 3\necho skipped\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := runShell(t, dir, `source lib.rsh; echo "after:$?"`)
	if got.stdout != "inside\nafter:3\n" || got.result.ExitCode != 0 {
		t.Fatalf("stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}

	got = runShell(t, dir, `fn caller() { source lib.rsh; echo "fn:$?" }; caller; echo "top:$?"`)
	if got.stdout != "inside\nfn:3\ntop:0\n" || got.result.ExitCode != 0 {
		t.Fatalf("inside fn: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}
}

func TestSpecialParams_StarAndZero(t *testing.T) {
	got := runShell(t, "", `fn f { echo "$*:${*}:${*:+"yes"}" }; f a b c; f`)
	if got.stdout != "a b c:a b c:yes\n::\n" || got.result.ExitCode != 0 {
		t.Fatalf("stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}

	s, out, errBuf := newTestSession(t)
	s.SetArg0("demo.rsh")
	res := s.Exec(context.Background(), `echo "$0:${0}"`)
	if res.ExitCode != 0 || out.String() != "demo.rsh:demo.rsh\n" {
		t.Fatalf("arg0: stdout=%q stderr=%q code=%d err=%v", out.String(), errBuf.String(), res.ExitCode, res.Err)
	}
}

func TestInlineEnv_AppliesToFunctionsAndBuiltinsWithoutLeaking(t *testing.T) {
	got := runShell(t, "", `fn show { /usr/bin/printenv INLINE_K }; INLINE_K=val show; echo "after=$INLINE_K"`)
	if got.stdout != "val\nafter=\n" || got.result.ExitCode != 0 {
		t.Fatalf("function: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}

	got = runShell(t, "", `INLINE_K=orig; export INLINE_K; fn show { /usr/bin/printenv INLINE_K }; INLINE_K=tmp show; /usr/bin/printenv INLINE_K`)
	if got.stdout != "tmp\norig\n" || got.result.ExitCode != 0 {
		t.Fatalf("restore existing: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}

	dir := t.TempDir()
	sub := filepath.Join(dir, "home_sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got = runShell(t, dir, `HOME="`+sub+`" cd; pwd; test "$HOME" != "`+sub+`" && echo restored`)
	if !strings.HasPrefix(got.stdout, sub+"\n") || !strings.HasSuffix(got.stdout, "restored\n") || got.result.ExitCode != 0 {
		t.Fatalf("builtin HOME=sub cd: stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}
}

func TestAlias_OverridesBuiltinOnceAndAllowsBypass(t *testing.T) {
	got := runShell(t, "", `alias echo='echo prefix'; echo body; 'echo' quoted; command echo bypassed`)
	if got.stdout != "prefix body\nquoted\nbypassed\n" || got.result.ExitCode != 0 {
		t.Fatalf("stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}
}

func TestForAndFn_AllowNewlineBeforeOpenBrace(t *testing.T) {
	got := runShell(t, "", "for x in 1 2\n{\n echo $x\n}\nfn greet(w)\n{\n echo hi $w\n}\ngreet all\n")
	if got.stdout != "1\n2\nhi all\n" || got.result.ExitCode != 0 {
		t.Fatalf("stdout=%q stderr=%q code=%d err=%v", got.stdout, got.stderr, got.result.ExitCode, got.result.Err)
	}
}
