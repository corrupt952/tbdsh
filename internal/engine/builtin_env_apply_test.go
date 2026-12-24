package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEnvApply_JSONObjectAndRollback_HidesValuesAndRestores(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newCSVSession(t)
	s.SetEnv("EXISTING", "oldval")
	s.SetEnv("REMOVE_ME", "gone")

	tbl, code, err := s.EvalString(ctx, `env-apply '{"NEW_VAR":"s3cr3t","EXISTING":"newval","REMOVE_ME":null}'`)
	if err != nil || code != 0 || tbl == nil || tbl.RowCount() != 3 {
		t.Fatalf("env-apply: code=%d err=%v tbl=%v", code, err, tbl)
	}
	var buf bytes.Buffer
	_ = tbl.PrintFormatted(&buf, 0, "csv", false, true)
	if strings.Contains(buf.String(), "s3cr3t") || strings.Contains(buf.String(), "newval") {
		t.Fatalf("the summary prints values:\n%s", buf.String())
	}
	env := s.Env()
	if env["NEW_VAR"] != "s3cr3t" || env["EXISTING"] != "newval" {
		t.Fatalf("env = %+v", env)
	}
	if _, ok := env["REMOVE_ME"]; ok {
		t.Fatalf("REMOVE_ME is still set")
	}

	rolled, code, err := s.EvalString(ctx, `env-rollback`)
	if err != nil || code != 0 || rolled == nil || rolled.RowCount() != 3 {
		t.Fatalf("env-rollback: code=%d err=%v tbl=%v", code, err, rolled)
	}
	env = s.Env()
	if _, ok := env["NEW_VAR"]; ok {
		t.Fatalf("NEW_VAR survived the rollback")
	}
	if env["EXISTING"] != "oldval" || env["REMOVE_ME"] != "gone" {
		t.Fatalf("restored EXISTING=%q REMOVE_ME=%q", env["EXISTING"], env["REMOVE_ME"])
	}
}

func TestEnvApply_InvalidKey_Fails(t *testing.T) {
	s, _, _ := newCSVSession(t)
	for _, bad := range []string{`{"":"x"}`, `{"A=B":"x"}`, `{"A\u0000B":"x"}`} {
		if _, code, err := s.EvalString(context.Background(), `env-apply '`+bad+`'`); err == nil || code == 0 {
			t.Errorf("%s: code=%d err=%v", bad, code, err)
		}
	}
}

func TestEnvApply_PipedJSON_Applies(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newCSVSession(t)
	tbl, code, err := s.EvalString(ctx, `echo '{"PIPED_KEY":"yes"}' | env-apply`)
	if err != nil || code != 0 || tbl.RowCount() != 1 || s.Env()["PIPED_KEY"] != "yes" {
		t.Fatalf("code=%d err=%v PIPED_KEY=%q", code, err, s.Env()["PIPED_KEY"])
	}
}

func TestEnvApply_Scoped_RollsBackOnLeavingTheDirectory(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newCSVSession(t)
	tmp := t.TempDir()
	proj := filepath.Join(tmp, "proj")
	sub := filepath.Join(proj, "sub")
	other := filepath.Join(tmp, "other")
	for _, d := range []string{proj, sub, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	execAll(t, s, "cd "+proj)
	if _, code, err := s.EvalString(ctx, `env-apply --scoped '{"SCOPED_VAR":"active"}'`); err != nil || code != 0 {
		t.Fatalf("scoped env-apply: code=%d err=%v", code, err)
	}
	execAll(t, s, "cd "+sub)
	if got := s.Env()["SCOPED_VAR"]; got != "active" {
		t.Fatalf("inside a subdirectory SCOPED_VAR = %q", got)
	}
	execAll(t, s, "cd "+other)
	if _, ok := s.Env()["SCOPED_VAR"]; ok {
		t.Fatalf("SCOPED_VAR survived leaving the directory")
	}
}

func TestEnvApply_NuCSV_SetsAndHidesThenRollsBack(t *testing.T) {
	s := NewSession(Options{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}})
	s.SetEnv("OLD_VAR", "legacy")
	s.SetEnv("KEEP_VAR", "stay")
	payload := "set,TOOL_PATH,/opt/mise/bin:/usr/bin\n" +
		"set,__MISE_DIFF,eJx123456\n" +
		"set,QUOTED,\"hello, world\nline2\"\n" +
		"hide,OLD_VAR\n"
	tbl, err := s.builtinEnvApply([]string{"--format", "auto"}, strings.NewReader(payload))
	if err != nil || tbl == nil || tbl.RowCount() != 4 {
		t.Fatalf("err=%v tbl=%v", err, tbl)
	}
	env := s.Env()
	for key, want := range map[string]string{
		"TOOL_PATH":   "/opt/mise/bin:/usr/bin",
		"__MISE_DIFF": "eJx123456",
		"QUOTED":      "hello, world\nline2",
		"KEEP_VAR":    "stay",
	} {
		if env[key] != want {
			t.Errorf("%s = %q, want %q", key, env[key], want)
		}
	}
	if _, exists := env["OLD_VAR"]; exists {
		t.Errorf("OLD_VAR was not hidden")
	}

	if _, err := s.builtinEnvRollback(); err != nil {
		t.Fatal(err)
	}
	env = s.Env()
	if env["OLD_VAR"] != "legacy" {
		t.Errorf("OLD_VAR = %q after rollback", env["OLD_VAR"])
	}
	if _, exists := env["TOOL_PATH"]; exists {
		t.Errorf("TOOL_PATH survived the rollback")
	}
}

func TestEnvApply_BlankInput_PushesNoTransaction(t *testing.T) {
	s := NewSession(Options{})
	tbl, err := s.builtinEnvApply([]string{"--format", "nu"}, strings.NewReader("   \n\n"))
	if err != nil || tbl == nil || tbl.RowCount() != 0 || len(s.envTxStack) != 0 {
		t.Fatalf("err=%v tbl=%v frames=%d", err, tbl, len(s.envTxStack))
	}
}

func TestEnvApply_QuietWithoutTransaction_AppliesSilently(t *testing.T) {
	s := NewSession(Options{})
	tbl, err := s.builtinEnvApply([]string{"-q", "--no-tx"}, strings.NewReader("set,FAST_HOOK,ok\n"))
	if err != nil || tbl != nil || s.Env()["FAST_HOOK"] != "ok" || len(s.envTxStack) != 0 {
		t.Fatalf("err=%v tbl=%v value=%q frames=%d", err, tbl, s.Env()["FAST_HOOK"], len(s.envTxStack))
	}
}

func TestEnvApply_JSONOperationList_SetsAndHides(t *testing.T) {
	s := NewSession(Options{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}})
	s.SetEnv("FAST_HOOK", "ok")
	ops := `[{"op":"set","key":"SALLY_ENV","value":"prod"},{"op":"hide","key":"FAST_HOOK"}]`
	tbl, code, err := s.EvalString(context.Background(), `env-apply '`+ops+`'`)
	if err != nil || code != 0 || tbl == nil || tbl.RowCount() != 2 {
		t.Fatalf("code=%d err=%v tbl=%v", code, err, tbl)
	}
	if _, exists := s.Env()["FAST_HOOK"]; exists || s.Env()["SALLY_ENV"] != "prod" {
		t.Fatalf("env = %+v", s.Env())
	}
}

func TestEnvApply_ConflictingFlagsOrBrokenNuRow_Fails(t *testing.T) {
	s := NewSession(Options{})
	for _, c := range []struct {
		args  []string
		input string
	}{
		{[]string{"--scoped", "--no-tx"}, "set,A,1\n"},
		{[]string{"--format", "nu"}, "bogus,A,1\n"},
		{[]string{"--format", "nu"}, "set,ONLY_KEY\n"},
		{[]string{"--format", "nu"}, "set,BAD=KEY,val\n"},
	} {
		if _, err := s.builtinEnvApply(c.args, strings.NewReader(c.input)); err == nil {
			t.Errorf("%q %q: no error", c.args, c.input)
		}
	}
}

func TestEnvApply_FromDirectoryHooks_FollowsTheDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	tmp := t.TempDir()
	projDir := filepath.Join(tmp, "myproj")
	otherDir := filepath.Join(tmp, "other")
	for _, d := range []string{projDir, otherDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakeMise := filepath.Join(tmp, "fake-mise")
	script := `#!/bin/sh
case "$PWD" in
  */myproj)
    if [ "$__MISE_DIFF" = "in_myproj" ]; then
      exit 0
    fi
    printf 'set,MISE_TOOL_VER,go-1.24\nset,__MISE_DIFF,in_myproj\n'
    ;;
  *)
    if [ "$__MISE_DIFF" = "in_myproj" ]; then
      printf 'hide,MISE_TOOL_VER\nhide,__MISE_DIFF\n'
    fi
    ;;
esac
`
	if err := os.WriteFile(fakeMise, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var outBuf, errBuf bytes.Buffer
	s := NewSession(Options{Stdout: &outBuf, Stderr: &errBuf})
	s.cwd = otherDir
	ctx := context.Background()
	hookCmd := fakeMise + ` hook-env -s nu | env-apply -q --no-tx`
	execAll(t, s, `hook add chpwd "`+hookCmd+`"`, `hook add precmd "`+hookCmd+`"`)

	execAll(t, s, `cd "`+projDir+`"`)
	if s.Env()["MISE_TOOL_VER"] != "go-1.24" || s.Env()["__MISE_DIFF"] != "in_myproj" {
		t.Fatalf("not applied: MISE_TOOL_VER=%q stderr=%q", s.Env()["MISE_TOOL_VER"], errBuf.String())
	}
	if outBuf.Len() != 0 || errBuf.Len() != 0 {
		t.Fatalf("the hook printed: out=%q err=%q", outBuf.String(), errBuf.String())
	}

	s.RunPreCmdHooks(ctx)
	if s.Env()["MISE_TOOL_VER"] != "go-1.24" || errBuf.Len() != 0 {
		t.Fatalf("empty output changed something: %q err=%q", s.Env()["MISE_TOOL_VER"], errBuf.String())
	}

	execAll(t, s, `cd "`+otherDir+`"`)
	for _, key := range []string{"MISE_TOOL_VER", "__MISE_DIFF"} {
		if _, exists := s.Env()[key]; exists {
			t.Errorf("%s survived leaving the directory", key)
		}
	}
	if len(s.envTxStack) != 0 {
		t.Errorf("--no-tx pushed %d frames", len(s.envTxStack))
	}
}

func TestEnvApplyScope_SymlinkedBaseDirectory_ContainsItsSubdirectory(t *testing.T) {
	tmp := t.TempDir()
	realDir := filepath.Join(tmp, "real")
	subDir := filepath.Join(realDir, "sub")
	linkDir := filepath.Join(tmp, "link")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	if !isResolvedPathWithin(resolveCleanPath(subDir), resolveCleanPath(linkDir)) {
		t.Fatalf("%s is not within %s", subDir, linkDir)
	}
}
