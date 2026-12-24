package repl

import (
	"strings"
	"testing"
)

func TestViNormal_EnterOnIncompleteInput_ContinuesInInsertMode(t *testing.T) {
	cfg := Config{ViMode: true, NeedsContinuation: func(text string) bool { return strings.HasSuffix(text, "|") }}
	if got := typeLine(t, cfg, nil, "ls |", keysEsc, "0\r", "sort\r"); got != "ls |\nsort" {
		t.Fatalf("line = %q", got)
	}
}

func TestPaste_InViNormalMode_LeavesCursorOnCharacter(t *testing.T) {
	got := typeLine(t, Config{ViMode: true}, nil, keysEsc, keysPasteStart+"cd"+keysPasteEnd, "x", "\r")
	if got != "c" {
		t.Fatalf("line = %q, want c", got)
	}
}

func TestComplete_MenuSelectionUndone_RestoresTypedWord(t *testing.T) {
	cfg := Config{Complete: func(string, int) []Candidate { return []Candidate{{Value: "one"}, {Value: "two"}} }}
	cases := map[string]string{
		"\t" + keysUndo:             "x o",
		"\t!" + keysUndo + keysUndo: "x o",
		"\t" + keysEsc + keysUndo:   "x ",
	}
	for keys, want := range cases {
		if got := typeLine(t, cfg, nil, "x o", keys, "\r"); got != want {
			t.Errorf("keys %q: line = %q, want %q", keys, got, want)
		}
	}
}

func TestReverseSearch_UnknownKey_KeepsSearching(t *testing.T) {
	got := typeLine(t, Config{}, []string{"echo old", "echo new"}, keysCtrlR, "\x1b[15~", "old", "\r")
	if got != "echo old" {
		t.Fatalf("line = %q, want echo old", got)
	}
}

func TestInterrupt_AfterUndo_ExpandsAbbreviationOnNextLine(t *testing.T) {
	got := typeLine(t, Config{AbbrevFunc: testAbbreviations}, nil, "a"+keysUndo+keysCtrlC, keysPasteStart+"ll"+keysPasteEnd+"\r")
	if got != "ls -la" {
		t.Fatalf("line = %q", got)
	}
}

func TestAbbreviation_AfterNewlineOrBackground_IsExpanded(t *testing.T) {
	cases := map[string]string{
		"echo a\ngst":     "echo a\ngit status",
		"sleep 1 & gst":   "sleep 1 & git status",
		"a &\ngst":        "a &\ngit status",
		"a 2>&1 gst":      "a 2>&1 gst",
		"a >&2 gst":       "a >&2 gst",
		"a &> gst":        "a &> gst",
		"echo 'a\nb' gst": "echo 'a\nb' gst",
	}
	for text, want := range cases {
		if got, _ := newLineBuffer(text).withAbbreviationExpanded(testAbbreviations); got.text() != want {
			t.Errorf("expand(%q) = %q, want %q", text, got.text(), want)
		}
	}
}

func TestCompleteCommandsAndPaths_AfterNewlineOrBackground_ListsCommands(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, line := range []string{"ls\ntbd", "sleep 1 & tbd", "a || tbd"} {
		got := valuesOf(completeCommandsAndPaths(line, len(line), []string{"tbdsh_builtin"}))
		if got != "tbdsh_builtin(builtin) " {
			t.Errorf("complete(%q) = %q", line, got)
		}
	}
}

func TestHighlight_EscapedQuote_DoesNotOpenString(t *testing.T) {
	h := newHighlighter(Config{CommandExists: func(string) bool { return true }, IsUnitLiteral: func(string) bool { return false }})
	got := h.highlight(`echo \" a\ b | ls`)
	if strings.Contains(got, ansiYellow) || !strings.Contains(got, ansiGreen+"ls") {
		t.Errorf("highlight = %q", got)
	}
}
