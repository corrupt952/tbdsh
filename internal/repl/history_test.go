package repl

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func openHistory(t *testing.T, path string) *Editor {
	t.Helper()
	e, err := New(Config{HistoryPath: path, MaxHistory: 1000})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return e
}

func writeHistoryFile(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAddHistoryRecord_ConsecutiveDuplicate_IsKeptOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tbdsh", "history")
	e := openHistory(t, path)
	for _, command := range []string{"ls -la /tmp", "git status", "git switch -c feat/repl", "git status", "git status"} {
		e.AddHistoryRecord(HistoryEntry{Command: command})
	}
	if got := len(e.History()); got != 4 {
		t.Fatalf("entries in memory = %d, want 4", got)
	}
	if got := len(openHistory(t, path).History()); got != 4 {
		t.Fatalf("entries after reload = %d, want 4", got)
	}
}

func TestAddHistoryRecord_NoHistory_WritesNoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	e, err := New(Config{HistoryPath: path, NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	e.AddHistoryRecord(HistoryEntry{Command: "secret command"})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("history file exists, err=%v", err)
	}
}

func TestAddHistoryRecord_MissingDir_UsesCurrentDir(t *testing.T) {
	e, err := New(Config{NoHistory: true, CurrentDirFunc: func() string { return "/repo/app/" }})
	if err != nil {
		t.Fatal(err)
	}
	e.AddHistoryRecord(HistoryEntry{Command: "ls"})
	if got := e.History()[0].Dir; got != "/repo/app" {
		t.Fatalf("dir = %q, want /repo/app", got)
	}
}

func TestDefaultHistoryPath_XDGConfigHome_IsUsed(t *testing.T) {
	t.Setenv("TBDSH_HISTFILE", "")
	t.Setenv("HISTFILE", "")
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := DefaultHistoryPath(), filepath.Join("/xdg", "tbdsh", "history"); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestLoadHistory_EveryLineFormat_IsParsed(t *testing.T) {
	e := openHistory(t, writeHistoryFile(t,
		"plain legacy line",
		"1700000000\ttsv two col",
		"1700000001\t/repo/old\ttsv three col",
		`{"cmd":"old json cmd","dir":"/repo/json"}`,
		`{"cmd":"echo broken","dir":"/repo/bad","exit":2,"dur_ms":15}`,
	))
	want := []HistoryEntry{
		{Command: "plain legacy line"},
		{Command: "tsv two col", Timestamp: time.Unix(1700000000, 0)},
		{Command: "tsv three col", Dir: "/repo/old", Timestamp: time.Unix(1700000001, 0)},
		{Command: "old json cmd", Dir: "/repo/json"},
		{Command: "echo broken", Dir: "/repo/bad", ExitCode: 2, DurationMs: 15},
	}
	got := e.History()
	if len(got) != len(want) {
		t.Fatalf("entries = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAddHistoryRecord_ResultFields_SurviveReload(t *testing.T) {
	path := writeHistoryFile(t, "1700000000\tfirst")
	at := time.Unix(1700000100, 0).UTC()
	want := []HistoryEntry{
		{Command: "ls | where size > 1GB", Dir: "/repo/app", Timestamp: at, DurationMs: 42, HasRows: true},
		{Command: "deploy prod", Dir: "/repo/app", Timestamp: at.Add(time.Second), ExitCode: 1, DurationMs: 1234, Rows: 7, HasRows: true},
	}
	e := openHistory(t, path)
	for _, entry := range want {
		e.AddHistoryRecord(entry)
	}
	e.AddHistoryRecord(HistoryEntry{Command: "tab\tand \\ slash", Dir: "/var/log", Timestamp: at})

	got := openHistory(t, path).History()
	if len(got) != 4 {
		t.Fatalf("entries = %+v, want 4", got)
	}
	for i, entry := range want {
		if got[i+1] != entry {
			t.Errorf("entry = %+v, want %+v", got[i+1], entry)
		}
	}
	if got[3].Command != "tab\tand \\ slash" || got[3].Dir != "/var/log" {
		t.Errorf("escaped entry = %+v", got[3])
	}
}

func TestSyncHistory_MultilineCommandFromAnotherEditor_IsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	writer, reader := openHistory(t, path), openHistory(t, path)
	command := "ls |\n  where size > 1MB |\n  sort -r"
	writer.AddHistoryRecord(HistoryEntry{Command: command, Dir: "/repo"})

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored HistoryEntry
	if err := json.Unmarshal(raw, &stored); err != nil || stored.Command != command {
		t.Fatalf("file = %q (err %v), want one JSON line with %q", raw, err, command)
	}
	if err := reader.history.sync(); err != nil {
		t.Fatal(err)
	}
	if got := reader.History(); len(got) != 1 || got[0].Command != command {
		t.Fatalf("entries after sync = %+v, want %q", got, command)
	}
}

func TestAddHistoryRecord_ConcurrentEditors_KeepEveryEntry(t *testing.T) {
	const editors, perEditor = 4, 20
	path := filepath.Join(t.TempDir(), "history")
	var wg sync.WaitGroup
	for i := 0; i < editors; i++ {
		e := openHistory(t, path)
		name := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perEditor; j++ {
				e.AddHistoryRecord(HistoryEntry{Command: fmt.Sprintf("echo tab-%d cmd-%d\nline2", name, j)})
			}
		}()
	}
	wg.Wait()
	if got := len(openHistory(t, path).History()); got != editors*perEditor {
		t.Fatalf("entries = %d, want %d", got, editors*perEditor)
	}
}

func TestRecall_HistoryFileShrankWhileBrowsing_DoesNotPanic(t *testing.T) {
	path := writeHistoryFile(t, "1700000000\tone", "1700000000\ttwo", "1700000000\tthree")
	ty := newTypist(t, 80, 10, Config{})
	ty.editor.history = &history{path: path, limit: 100}
	if err := ty.editor.history.sync(); err != nil {
		t.Fatal(err)
	}
	ty.press("draft"+keysUp+keysUp+keysUp, func() {
		ty.screen.expect("oldest entry", 0, 5, "> one")
		if err := os.WriteFile(path, []byte("1700000000\tonly\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	ty.press(keysCtrlR+keysCtrlG+keysUp, nil)
	ty.press(keysDown, func() { ty.screen.expect("remaining entry", 0, 6, "> only") })
	ty.press(keysDown, func() { ty.screen.expect("draft", 0, 7, "> draft") })
	ty.expectLine("draft")
}

func TestRecall_DownPastNewest_RestoresDraft(t *testing.T) {
	got := typeLine(t, Config{}, []string{"first", "second"}, "draft", keysUp, keysUp, keysDown, keysDown, " kept\r")
	if got != "draft kept" {
		t.Fatalf("line = %q, want %q", got, "draft kept")
	}
}

func TestMoveUp_MultilineInput_MovesInsideBeforeHistory(t *testing.T) {
	got := typeLine(t, Config{}, []string{"old"}, "ab"+keysAltEnter+"cd", keysUp, "X", "\r")
	if got != "abX\ncd" {
		t.Fatalf("line = %q, want %q", got, "abX\ncd")
	}
}
