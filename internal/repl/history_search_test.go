package repl

import (
	"strings"
	"testing"
)

func commandsOf(entries []HistoryEntry) string {
	commands := make([]string, len(entries))
	for i, entry := range entries {
		commands[i] = entry.Command
	}
	return strings.Join(commands, ", ")
}

func searchable(entries ...HistoryEntry) *history {
	h := &history{limit: 100}
	for _, entry := range entries {
		h.add(entry)
	}
	return h
}

func TestSearch_MatchKinds_RankPrefixThenSubstringThenSubsequence(t *testing.T) {
	h := searchable(
		HistoryEntry{Command: "g x t status"},
		HistoryEntry{Command: "echo gst done"},
		HistoryEntry{Command: "gst --short"},
		HistoryEntry{Command: "unrelated"},
	)
	got := commandsOf(h.search(historyQuery{text: "GST"}))
	if want := "gst --short, echo gst done, g x t status"; got != want {
		t.Fatalf("matches = %q, want %q", got, want)
	}
}

func TestSearch_SameKind_RanksDirThenSuccess(t *testing.T) {
	h := searchable(
		HistoryEntry{Command: "test alpha", Dir: "/other", ExitCode: 1},
		HistoryEntry{Command: "test beta", Dir: "/other"},
		HistoryEntry{Command: "test gamma", Dir: "/here", ExitCode: 1},
		HistoryEntry{Command: "test delta", Dir: "/here"},
	)
	got := commandsOf(h.search(historyQuery{text: "test ", dir: "/here"}))
	if want := "test delta, test gamma, test beta, test alpha"; got != want {
		t.Fatalf("matches = %q, want %q", got, want)
	}
	got = commandsOf(h.search(historyQuery{text: "test ", dir: "/here", onlyDir: true}))
	if want := "test delta, test gamma"; got != want {
		t.Fatalf("matches in dir = %q, want %q", got, want)
	}
}

func TestSearch_RepeatedCommand_KeepsNewestThatPassesFilters(t *testing.T) {
	h := searchable(
		HistoryEntry{Command: "build app", DurationMs: 100},
		HistoryEntry{Command: "noop"},
		HistoryEntry{Command: "build app", ExitCode: 2, DurationMs: 25},
	)
	if got := h.search(historyQuery{text: "build"}); len(got) != 1 || got[0].ExitCode != 2 {
		t.Fatalf("matches = %+v, want the newest run", got)
	}
	if got := h.search(historyQuery{text: "build", onlyOK: true}); len(got) != 1 || got[0].DurationMs != 100 {
		t.Fatalf("matches = %+v, want the older successful run", got)
	}
}

func TestSearch_MinDuration_DropsFasterCommands(t *testing.T) {
	h := searchable(
		HistoryEntry{Command: "fast cmd", DurationMs: 25},
		HistoryEntry{Command: "mid cmd", DurationMs: 250},
		HistoryEntry{Command: "slow cmd", DurationMs: 1500},
	)
	for minMs, want := range map[int64]string{0: "mid cmd, slow cmd, fast cmd", 100: "mid cmd, slow cmd", 1000: "slow cmd"} {
		if got := commandsOf(h.search(historyQuery{text: "cmd", minDurationMs: minMs})); got != want {
			t.Errorf("min %dms: matches = %q, want %q", minMs, got, want)
		}
	}
}

func TestSuggest_CurrentDirEntry_WinsOverFrequency(t *testing.T) {
	h := searchable(
		HistoryEntry{Command: "go test ./pkg/alpha", Dir: "/repo/a"},
		HistoryEntry{Command: "go test ./pkg/beta", Dir: "/repo/b"},
		HistoryEntry{Command: "ls", Dir: "/repo/b"},
		HistoryEntry{Command: "go test ./pkg/beta", Dir: "/repo/b"},
		HistoryEntry{Command: "go test ./pkg/gamma", Dir: "/repo/c"},
		HistoryEntry{Command: "go test ./pkg/other", Dir: "/repo/z"},
	)
	if got := h.suggest("go test", "/repo/a"); got != "go test ./pkg/alpha" {
		t.Errorf("in /repo/a = %q", got)
	}
	if got := h.suggest("go test", "/repo/new"); got != "go test ./pkg/beta" {
		t.Errorf("elsewhere = %q, want the most used", got)
	}
	if got := h.suggest("nomatch", "/repo/a"); got != "" {
		t.Errorf("no match = %q, want empty", got)
	}
}

func TestSuggestion_RightAtLineEnd_AcceptsAllAndAltRightOneWord(t *testing.T) {
	past := []string{"git commit -m fix"}
	if got := typeLine(t, Config{}, past, "git ", keysRight, "\r"); got != "git commit -m fix" {
		t.Errorf("Right = %q", got)
	}
	if got := typeLine(t, Config{}, past, "git ", "\x1bf", "\r"); got != "git commit -" {
		t.Errorf("Alt-Right once = %q", got)
	}
	if got := typeLine(t, Config{}, past, "git ", "\x1bf\x1bf", "\r"); got != "git commit -m " {
		t.Errorf("Alt-Right twice = %q", got)
	}
}
