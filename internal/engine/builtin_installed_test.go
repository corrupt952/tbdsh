package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func installEchoing(t *testing.T, names ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts are not executable on windows")
	}
	scripts := make(map[string]string, len(names))
	for _, name := range names {
		scripts[name] = `echo "installed ` + name + `: $*"`
	}
	installOnly(t, scripts)
}

func TestSharedName_UsageOnlyTheInstalledCommandHas_RunsIt(t *testing.T) {
	installEchoing(t, "ls", "ps", "df", "du", "open", "tee", "join", "rename", "last", "pwd", "which", "kill", "watch", "http", "node")
	dir := t.TempDir()
	writeFixture(t, dir, "page.pdf", "%PDF-1.7\n")
	writeFixture(t, dir, "t.csv", "a\n1\n")
	for _, args := range []string{
		"ls -ltr",
		"ls -S .",
		"ps aux",
		"ps -ef",
		"df -T",
		"du -k .",
		"open .",
		"open -a Safari t.csv",
		"open https://example.com/data.json",
		"open mailto:someone@example.com",
		"open page.pdf",
		"open page.pdf t.csv",
		"tee -a log",
		"join a.txt b.txt",
		"rename a b t.csv",
		"last -n 5",
		"last reboot",
		"pwd -P",
		"which -a node",
		"kill -l",
		"watch -x date",
		"http example.com",
		"http --download get https://example.com",
		"http post example.com name=value",
		"node",
		"node -v",
		"node add",
		"node list",
	} {
		name, rest, _ := strings.Cut(args, " ")
		want := strings.TrimSpace("installed "+name+": "+rest) + "\n"
		run := runLine(dir, args)
		if got := strings.TrimSpace(run.stdout) + "\n"; run.code != 0 || got != want {
			t.Errorf("%s: code=%d stdout=%q message=%q, want %q", args, run.code, run.stdout, run.message(), want)
		}
	}
}

func TestSharedName_UsageTheBuiltinHas_KeepsTheTable(t *testing.T) {
	installEchoing(t, "ls", "ps", "df", "du", "open", "join", "rename")
	dir := t.TempDir()
	writeFixture(t, dir, "t.csv", "k,v\n1,2\n")
	writeFixture(t, dir, "notes.txt", "one\n")
	writeFixture(t, dir, "empty", "")
	for line, column := range map[string]string{
		"ls -la":                           "name",
		"ps":                               "pid",
		"df -h .":                          "mount",
		"du -sh .":                         "disk_bytes",
		"open t.csv":                       "k",
		"open notes.txt":                   "line",
		"open empty":                       "line",
		"open t.csv | join t.csv on k":     "v_right",
		"open t.csv | rename k key":        "key",
		"echo x | rename line text":        "text",
		"open t.csv | where k == 1 | ls .": "name",
	} {
		run := runLine(dir, line)
		if run.code != 0 || run.table == nil || run.table.FindCol(column) < 0 {
			t.Errorf("%s: code=%d stdout=%q message=%q, want a table with %s", line, run.code, run.stdout, run.message(), column)
		}
	}
}

func TestSharedName_BuiltinRejectsAValue_DoesNotRunTheInstalledCommand(t *testing.T) {
	installEchoing(t, "ls", "du", "open", "http")
	for _, line := range []string{"ls missing", "du -d x", "open missing.csv", "http get", "http get http://127.0.0.1:1 -H bad"} {
		if run := runLine(t.TempDir(), line); run.code == 0 || run.stdout != "" {
			t.Errorf("%s: code=%d stdout=%q, want the builtin's own error", line, run.code, run.stdout)
		}
	}
}

func TestSharedName_ReadOnlyScope_NeverRunsTheInstalledCommand(t *testing.T) {
	installEchoing(t, "ls", "open")
	for _, line := range []string{`sandbox --ro { ls -t }`, `sandbox --ro { open -a Safari }`} {
		if run := runLine(t.TempDir(), line); run.code == 0 || run.stdout != "" {
			t.Errorf("%s: code=%d stdout=%q, want a failure", line, run.code, run.stdout)
		}
	}
}

func TestSharedName_NodeQuery_NeverRunsTheInstalledCommand(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	installOnly(t, map[string]string{"ls": "echo > " + marker, "open": "echo > " + marker})
	s, _, _ := newTestSession(t)
	for _, op := range []string{"ls -t", "open -a Safari"} {
		if _, code, err := s.EvalNodeQuery(context.Background(), []string{op}, nil); err == nil && code == 0 {
			t.Errorf("%s: succeeded, want the builtin's error", op)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a node query started the installed command")
	}
}

func TestSharedName_FunctionOfThatName_Wins(t *testing.T) {
	installEchoing(t, "ls")
	if run := runLine(t.TempDir(), `fn ls() { echo mine }; ls -t`); run.stdout != "mine\n" {
		t.Errorf("stdout=%q message=%q", run.stdout, run.message())
	}
}

func TestSharedName_InstalledCommandInAPipeline_FeedsTheNextStage(t *testing.T) {
	installEchoing(t, "ls")
	run := runLine(t.TempDir(), `ls -t | take 1`)
	if got, want := columnStrings(run.table, "line"), []string{"installed ls: -t"}; !reflect.DeepEqual(got, want) {
		t.Errorf("lines=%q message=%q, want %q", got, run.message(), want)
	}
}

func TestTee_PipedText_IsCopiedUnchanged(t *testing.T) {
	const text = "a,b\n\"q\"\n"
	installOnly(t, nil)
	dir := t.TempDir()
	run := runLine(dir, `echo 'a,b
"q"' | tee log`)
	data, err := os.ReadFile(filepath.Join(dir, "log"))
	if err != nil || string(data) != text || run.stdout != text {
		t.Errorf("file=%q stdout=%q err=%v message=%q, want %q", data, run.stdout, err, run.message(), text)
	}
}

func TestWatchInterval_PlainNumber_IsSeconds(t *testing.T) {
	for raw, want := range map[string]string{"2": "2s", "0.5": "500ms", "250ms": "250ms"} {
		req, err := parseWatchArgs([]string{"-n", raw, "ls"})
		if err != nil || req.schedule.interval.String() != want {
			t.Errorf("-n %s: interval=%s err=%v, want %s", raw, req.schedule.interval, err, want)
		}
	}
}
