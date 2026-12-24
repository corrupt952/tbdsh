package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func isolateConfig(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("HISTFILE", filepath.Join(root, "history"))
	t.Setenv("TBDSH_HISTFILE", "")
	if err := os.Mkdir(filepath.Join(root, "tbdsh"), 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRun_PipedInput_ExitsWithStatusOfLastStatement(t *testing.T) {
	cases := []struct {
		src    string
		code   int
		stdout string
	}{
		{"", 0, ""},
		{"true\n", 0, ""},
		{"echo q\nfalse\n", 1, "q\n"},
		{"echo q\nexit 9\necho no\n", 9, "q\n"},
		{"no-such-command-for-tbdsh\n", 127, ""},
		{"false\necho $?\n", 0, "1\n"},
	}
	for _, c := range cases {
		var stdout, stderr bytes.Buffer
		code := run("tbdsh", nil, strings.NewReader(c.src), &stdout, &stderr)
		if code != c.code || stdout.String() != c.stdout {
			t.Errorf("%q: code = %d, stdout = %q, stderr = %q, want %d, %q", c.src, code, stdout.String(), stderr.String(), c.code, c.stdout)
		}
	}
}

func TestRun_ScriptWithSyntaxError_RunsEarlierStatementsAndExitsTwo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.rsh")
	writeFile(t, path, "#!/usr/bin/env tbdsh\necho before\necho (\necho after\n")
	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{path}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 || stdout.String() != "before\n" || !strings.Contains(stderr.String(), "line 3") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
}

func TestRun_UnusableInvocation_ReportsErrorAndExitCode(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.rsh")
	cases := []struct {
		args    []string
		code    int
		message string
	}{
		{[]string{missing}, 1, "missing.rsh"},
		{[]string{"--no-such-option"}, 2, "no-such-option"},
		{[]string{"--max-rows", "many", "-c", "true"}, 2, "max-rows"},
		{[]string{"-c"}, 2, "-c"},
		{[]string{"--format", "bogus", "-c", "ls " + t.TempDir()}, 1, "bogus"},
	}
	for _, c := range cases {
		var stdout, stderr bytes.Buffer
		code := run("tbdsh", c.args, strings.NewReader(""), &stdout, &stderr)
		if code != c.code || !strings.Contains(stderr.String(), c.message) {
			t.Errorf("%v: code = %d, stderr = %q, want %d containing %q", c.args, code, stderr.String(), c.code, c.message)
		}
	}
}

func TestRun_MaxRowsOption_LimitsPrintedRows(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "first"), "")
	writeFile(t, filepath.Join(dir, "second"), "")
	for _, c := range []struct {
		args   []string
		second bool
	}{
		{[]string{"-c", "ls " + dir + " | select name"}, true},
		{[]string{"--max-rows", "1", "-c", "ls " + dir + " | select name"}, false},
		{[]string{"--max-rows", "0", "-c", "ls " + dir + " | select name"}, true},
	} {
		var stdout, stderr bytes.Buffer
		code := run("tbdsh", c.args, strings.NewReader(""), &stdout, &stderr)
		if code != 0 || !strings.Contains(stdout.String(), "first") || strings.Contains(stdout.String(), "second") != c.second {
			t.Errorf("%v: code = %d, stdout = %q, stderr = %q", c.args, code, stdout.String(), stderr.String())
		}
	}
}

func TestStartupFiles_Options_SelectWhichFilesRun(t *testing.T) {
	root := isolateConfig(t)
	writeFile(t, filepath.Join(root, "tbdsh", "login.rsh"), "echo login\n")
	writeFile(t, filepath.Join(root, "tbdsh", "config.rsh"), "no-such-command-for-tbdsh\necho config\nx=$(echo set)\n")
	for _, c := range []struct {
		name string
		o    options
		want string
	}{
		{"plain", options{}, "config\nx=set\n"},
		{"login", options{login: true}, "login\nconfig\nx=set\n"},
		{"no config", options{login: true, noConfig: true}, "x=\n"},
	} {
		var stdout, stderr bytes.Buffer
		sh := newShell(c.o, strings.NewReader(""), &stdout, &stderr)
		sh.runStartupFiles(context.Background())
		sh.execute(context.Background(), "echo x=$x")
		sh.session.Close()
		if stdout.String() != c.want {
			t.Errorf("%s: stdout = %q, stderr = %q, want %q", c.name, stdout.String(), stderr.String(), c.want)
		}
	}
}

func TestConfigDir_WithoutXDGConfigHome_UsesHomeDotConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	if got, want := configDir(), filepath.Join(home, ".config", "tbdsh"); got != want {
		t.Fatalf("configDir() = %q, want %q", got, want)
	}
}

func closeAfterTest(t *testing.T, f *os.File) {
	t.Helper()
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
}

func runInteractiveLines(t *testing.T, lines string) (code int, stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	input := filepath.Join(dir, "input")
	writeFile(t, input, lines)
	in, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	closeAfterTest(t, in)
	screen, err := os.Create(filepath.Join(dir, "screen"))
	if err != nil {
		t.Fatal(err)
	}
	closeAfterTest(t, screen)
	var errOut bytes.Buffer
	sh := newShell(options{}, in, screen, &errOut)
	code = sh.runInteractive(context.Background())
	sh.session.Close()
	out, err := os.ReadFile(screen.Name())
	if err != nil {
		t.Fatal(err)
	}
	return code, string(out), errOut.String()
}

func TestInteractive_ContinuedLines_RunAsOneCommand(t *testing.T) {
	isolateConfig(t)
	code, stdout, stderr := runInteractiveLines(t, "for x in a b {\necho item-$x\n}\n\necho one |\ncat\nfalse\n")
	for _, want := range []string{"item-a\nitem-b\n", "one\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, stderr = %q, want %q", stdout, stderr, want)
		}
	}
	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
}

func TestInteractive_Exit_StopsReadingAndReturnsItsStatus(t *testing.T) {
	isolateConfig(t)
	code, stdout, stderr := runInteractiveLines(t, "exit 4\necho after\n")
	if code != 4 || strings.Contains(stdout, "after") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestInteractive_SecretSet_KeepsValueOutOfHistory(t *testing.T) {
	root := isolateConfig(t)
	_, stdout, stderr := runInteractiveLines(t, "secret set TOKEN hunter2value\necho kept\n")
	history, err := os.ReadFile(filepath.Join(root, "history"))
	if err != nil {
		t.Fatalf("read history: %v (stdout = %q, stderr = %q)", err, stdout, stderr)
	}
	if strings.Contains(string(history), "hunter2value") {
		t.Errorf("history holds the secret: %q", history)
	}
	var commands []string
	for _, line := range strings.Split(strings.TrimSpace(string(history)), "\n") {
		fields := strings.Split(line, "\t")
		commands = append(commands, fields[len(fields)-1])
	}
	want := []string{"secret set TOKEN " + redactedText, "echo kept"}
	if !reflect.DeepEqual(commands, want) {
		t.Errorf("history commands = %q, want %q", commands, want)
	}
}

func TestRun_EmptyCommandOption_IgnoresStdinAndExitsZero(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{"--no-config", "-c", ""}, strings.NewReader("echo leaked\n"), &stdout, &stderr)
	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
}

func TestRun_ScriptAndCommand_SetArgZero(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hello.rsh")
	writeFile(t, path, "echo \"$0|$1|$#|$*\"\n")
	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{"--no-config", path, "one", "two"}, strings.NewReader(""), &stdout, &stderr)
	want := path + "|one|2|one two\n"
	if code != 0 || stdout.String() != want {
		t.Fatalf("script: code = %d, stdout = %q, stderr = %q, want %q", code, stdout.String(), stderr.String(), want)
	}

	stdout.Reset()
	stderr.Reset()
	code = run("tbdsh", []string{"--no-config", "-c", `echo "$0"`}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.String() != "tbdsh\n" {
		t.Fatalf("-c: code = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
}
