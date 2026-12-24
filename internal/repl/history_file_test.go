package repl

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func historyEditor(t *testing.T, path string) *Editor {
	t.Helper()
	e, err := New(Config{HistoryPath: path, CurrentDirFunc: func() string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func commands(e *Editor) string {
	var out []string
	for _, entry := range e.History() {
		out = append(out, entry.Command)
	}
	return strings.Join(out, "|")
}

func writeHistory(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadHistory_OverlongLine_KeepsTheOtherEntries(t *testing.T) {
	path := writeHistory(t, "1\tbefore\n2\t"+strings.Repeat("x", 2<<20)+"\n3\tafter\n")
	got := historyEditor(t, path).History()
	if len(got) != 3 || got[0].Command != "before" || got[2].Command != "after" || len(got[1].Command) != 2<<20 {
		t.Fatalf("%d entries", len(got))
	}
}

func TestAddHistoryRecord_LongPastedCommand_SurvivesReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	long := strings.Repeat("\x01", 400<<10) + "\nend"
	e := historyEditor(t, path)
	e.AddHistoryRecord(HistoryEntry{Command: "before"})
	e.AddHistoryRecord(HistoryEntry{Command: long})
	reloaded := historyEditor(t, path).History()
	if len(reloaded) != 2 || reloaded[1].Command != long {
		t.Fatalf("%d entries after reload", len(reloaded))
	}
}

func TestAddHistoryRecord_FileEndsWithoutNewline_DoesNotJoinLines(t *testing.T) {
	path := writeHistory(t, "1\tfirst\n2\tcut off")
	historyEditor(t, path).AddHistoryRecord(HistoryEntry{Command: "next"})
	if got, want := commands(historyEditor(t, path)), "first|cut off|next"; got != want {
		t.Fatalf("history = %q, want %q", got, want)
	}
}

func TestLoadHistory_TruncatedResultRecord_IsSkipped(t *testing.T) {
	path := writeHistory(t, "1\tfirst\n{\"cmd\":\"half\",\"ts\":\"20\n\n3\tlast\n{}\n{ a brace command\n")
	if got, want := commands(historyEditor(t, path)), "first|last|{}|{ a brace command"; got != want {
		t.Fatalf("history = %q, want %q", got, want)
	}
}

func TestAddHistoryRecord_RepeatWithNewResult_IsPersisted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	e := historyEditor(t, path)
	e.AddHistoryRecord(HistoryEntry{Command: "make", Dir: "/a"})
	e.AddHistoryRecord(HistoryEntry{Command: "make", Dir: "/b", ExitCode: 2})
	got := historyEditor(t, path).History()
	if len(got) != 1 || got[0].ExitCode != 2 || got[0].Dir != filepath.Clean("/b") {
		t.Fatalf("history = %+v", got)
	}
}

func TestAddHistoryRecord_IdenticalRepeat_DoesNotGrowFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	e := historyEditor(t, path)
	e.AddHistoryRecord(HistoryEntry{Command: "ls", Dir: "/a"})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e.AddHistoryRecord(HistoryEntry{Command: "ls", Dir: "/a"})
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("file = %q, %v, want %q", after, err, before)
	}
}

func TestLoadHistory_ReadOnlyDirectory_StillReads(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission bits are not enforced")
	}
	path := writeHistory(t, "1\tkept\n")
	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(path), 0o700) })
	e := historyEditor(t, path)
	if got := commands(e); got != "kept" {
		t.Fatalf("history = %q, want kept", got)
	}
	e.AddHistoryRecord(HistoryEntry{Command: "new"})
	if got := commands(e); got != "kept|new" {
		t.Fatalf("history = %q", got)
	}
}

func TestLoadHistory_Limit_KeepsNewest(t *testing.T) {
	path := writeHistory(t, "1\ta\n2\tb\n3\tc\n")
	e, err := New(Config{HistoryPath: path, MaxHistory: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got := commands(e); got != "b|c" {
		t.Fatalf("history = %q", got)
	}
	e.AddHistoryRecord(HistoryEntry{Command: "d"})
	if got := commands(e); got != "c|d" {
		t.Fatalf("history after add = %q", got)
	}
}

func TestAddHistoryRecord_TabsAndBackslashes_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	want := "printf 'a\tb\\n' \\t\r x"
	historyEditor(t, path).AddHistoryRecord(HistoryEntry{Command: want, Dir: "/tmp/a\tb"})
	got := historyEditor(t, path).History()
	if len(got) != 1 || got[0].Command != want || got[0].Dir != filepath.Clean("/tmp/a\tb") {
		t.Fatalf("history = %+v", got)
	}
}

func TestDefaultHistoryPath_Variables_ArePreferredInOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("TBDSH_HISTFILE", "")
	t.Setenv("HISTFILE", "")
	if got, want := DefaultHistoryPath(), filepath.Join(home, ".config", "tbdsh", "history"); got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	t.Setenv("HISTFILE", "shared")
	if got := DefaultHistoryPath(); got != "shared" {
		t.Errorf("path = %q", got)
	}
	t.Setenv("TBDSH_HISTFILE", "own")
	if got := DefaultHistoryPath(); got != "own" {
		t.Errorf("path = %q", got)
	}
}

const historyWriterEnv = "TBDSH_REPL_HISTORY_WRITER"

func TestHistoryWriterProcess(t *testing.T) {
	path := os.Getenv(historyWriterEnv)
	if path == "" {
		return
	}
	e := historyEditor(t, path)
	for i := 0; i < 100; i++ {
		e.AddHistoryRecord(HistoryEntry{Command: os.Getenv(historyWriterEnv+"_NAME") + strconv.Itoa(i) + strings.Repeat("x", 5000)})
	}
}

func TestAddHistoryRecord_TwoProcesses_KeepEveryLineWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	var writers []*exec.Cmd
	for _, name := range []string{"a", "b"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHistoryWriterProcess$")
		cmd.Env = append(os.Environ(), historyWriterEnv+"="+path, historyWriterEnv+"_NAME="+name)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		writers = append(writers, cmd)
	}
	for _, cmd := range writers {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for _, entry := range historyEditor(t, path).History() {
		if !strings.HasSuffix(entry.Command, strings.Repeat("x", 5000)) || len(entry.Command) > 5004 {
			t.Fatalf("broken entry of %d bytes", len(entry.Command))
		}
		seen[entry.Command] = true
	}
	if len(seen) != 200 {
		t.Fatalf("%d distinct entries, want 200", len(seen))
	}
}
