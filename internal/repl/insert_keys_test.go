package repl

import (
	"io"
	"strings"
	"testing"
)

func TestEnter_CommentWithQuote_SubmitsWithoutContinuationCheck(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{})
	ty.press("echo hi # don't\r", func() { t.Error("Enter did not submit the line") })
	ty.expectLine("echo hi # don't")
	ty.screen.expect("submitted", 1, 0, "> echo hi # don't")
}

func TestEnter_NeedsContinuation_InsertsNewlineUntilComplete(t *testing.T) {
	var asked []string
	cfg := Config{NeedsContinuation: func(text string) bool {
		asked = append(asked, text)
		return strings.HasSuffix(text, "|")
	}}
	ty := newTypist(t, 80, 10, cfg)
	ty.press("ls |\r", func() { ty.screen.expect("continued", 1, 2, "> ls |", "·") })
	ty.press("sort\r", nil)
	ty.expectLine("ls |\nsort")
	ty.screen.expect("submitted", 2, 0, "> ls |", "· sort")
	if got, want := strings.Join(asked, "; "), "ls |; ls |\nsort"; got != want {
		t.Fatalf("checked texts = %q, want %q", got, want)
	}
}

func TestInsertNewline_AltEnterAndCtrlJ_DoNotSubmit(t *testing.T) {
	if got := typeLine(t, Config{}, nil, "a"+keysAltEnter+"b\nc", "\r"); got != "a\nb\nc" {
		t.Fatalf("line = %q", got)
	}
}

func TestPaste_WithNewlines_IsInsertedAtCursor(t *testing.T) {
	if got := typeLine(t, Config{}, nil, "ad"+keysLeft, keysPasteStart+"b\r\nc"+keysPasteEnd, "\r"); got != "ab\ncd" {
		t.Fatalf("line = %q", got)
	}
}

func TestEndOfInput_EmptyAndPendingLine(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{})
	if line, err := ty.readLine(); line != "" || err != io.EOF {
		t.Errorf("empty = %q, %v, want EOF", line, err)
	}
	if got := typeLine(t, Config{}, nil, "pending"); got != "pending" {
		t.Errorf("pending = %q", got)
	}
	ty = newTypist(t, 80, 10, Config{})
	ty.press("ab\x01"+keysCtrlD+keysCtrlD+keysCtrlD, nil)
	if line, err := ty.readLine(); line != "" || err != io.EOF {
		t.Errorf("Ctrl-D = %q, %v, want EOF after deleting", line, err)
	}
}

func TestInterrupt_CtrlC_StartsNewPrompt(t *testing.T) {
	prompts := 0
	ty := newTypist(t, 80, 10, Config{PromptFunc: func() string {
		prompts++
		return strings.Repeat(">", prompts) + " "
	}})
	ty.press("discard"+keysCtrlC, func() { ty.screen.expect("interrupted", 1, 3, "^C", ">>") })
	ty.press(keysUndo+"kept\r", nil)
	ty.expectLine("kept")
}

func TestYank_AltY_ReplacesWithOlderKill(t *testing.T) {
	cases := map[string]string{
		keysCtrlY:                             "alpha ",
		keysCtrlY + keysAltY:                  "beta",
		keysCtrlY + keysAltY + keysAltY:       "alpha ",
		keysCtrlY + keysLeft + keysAltY + "|": "alpha| ",
	}
	for keys, want := range cases {
		if got := typeLine(t, Config{}, nil, "alpha beta"+keysCtrlW+keysCtrlW, keys, "\r"); got != want {
			t.Errorf("keys %q: line = %q, want %q", keys, got, want)
		}
	}
}

func TestKillWordLeft_AfterSeparators_RemovesSeparatorsAndWord(t *testing.T) {
	cases := []struct {
		typed, want string
	}{
		{"ls /usr/" + keysCtrlW, "ls /"},
		{"ls /usr/" + keysCtrlW + keysCtrlW, ""},
		{"ls /usr/local/bin" + keysCtrlW + keysCtrlW, "ls /usr/"},
		{"cat my-file.txt " + keysCtrlW, "cat my-file."},
		{"cat my-file.txt" + keysCtrlW + keysCtrlW, "cat my-"},
		{"a | b" + keysCtrlW + keysCtrlW, ""},
		{"ls 日本/" + keysCtrlW, "ls "},
		{"alpha beta" + keysCtrlW, "alpha "},
		{"--" + keysCtrlW, ""},
		{"ls /usr/" + keysAltBackspace, "ls /"},
		{"ls /usr/x" + keysLeft + keysCtrlW, "ls /x"},
		{"ls /usr/" + keysCtrlW + keysCtrlY, "ls /usr/"},
	}
	for _, tc := range cases {
		if got := typeLine(t, Config{}, nil, tc.typed, "\r"); got != tc.want {
			t.Errorf("typed %q: line = %q, want %q", tc.typed, got, tc.want)
		}
	}
}

func TestMoveWordLeft_AfterSeparators_StopsAtWordStart(t *testing.T) {
	cases := []struct {
		typed, want string
	}{
		{"ls /usr/" + keysAltLeft + "|", "ls /|usr/"},
		{"ls /usr/" + keysAltLeft + keysAltLeft + "|", "|ls /usr/"},
		{"a_b.c" + keysAltLeft + keysAltLeft + "|", "a_|b.c"},
	}
	for _, tc := range cases {
		if got := typeLine(t, Config{}, nil, tc.typed, "\r"); got != tc.want {
			t.Errorf("typed %q: line = %q, want %q", tc.typed, got, tc.want)
		}
	}
}

func TestWordRight_AltDAndAltRight_StopAfterSeparators(t *testing.T) {
	cases := []struct {
		typed, want string
	}{
		{"ls /usr/bin\x01" + keysAltD, "usr/bin"},
		{"ls /usr/bin\x01" + keysAltD + keysAltD, "bin"},
		{"ls /usr/bin\x01" + keysAltRight + "|", "ls /|usr/bin"},
		{"ls /usr/bin\x01" + keysAltRight + keysAltRight + "|", "ls /usr/|bin"},
	}
	for _, tc := range cases {
		if got := typeLine(t, Config{}, nil, tc.typed, "\r"); got != tc.want {
			t.Errorf("typed %q: line = %q, want %q", tc.typed, got, tc.want)
		}
	}
}

func TestUndo_AfterKill_RestoresLine(t *testing.T) {
	if got := typeLine(t, Config{}, nil, "one two"+keysLeft+keysLeft+keysLeft+keysCtrlK, keysUndo, "\r"); got != "one two" {
		t.Fatalf("line = %q", got)
	}
}

func TestKillRing_ManyKills_KeepsNewest(t *testing.T) {
	var k killRing
	for i := 0; i < maxKills+8; i++ {
		k.push(string(rune('A' + i)))
	}
	if len(k.kills) != maxKills || k.latest() != string(rune('A'+maxKills+7)) {
		t.Fatalf("kills = %q", k.kills)
	}
	k.push(strings.Repeat("x", maxKillBytes))
	if len(k.kills) != 1 || k.bytes != maxKillBytes {
		t.Fatalf("%d kills of %d bytes after a full-size kill", len(k.kills), k.bytes)
	}
}

func TestUndoStack_ManyEdits_KeepsNewest(t *testing.T) {
	var u undoStack
	for i := 0; i < maxUndoSteps+16; i++ {
		u.push(newLineBuffer(strings.Repeat("a", i)))
	}
	top, _ := u.pop()
	if len(u.done) != maxUndoSteps-1 || len(top.runes) != maxUndoSteps+15 {
		t.Fatalf("%d steps left, newest of %d runes", len(u.done), len(top.runes))
	}
}

func testAbbreviations(word string) (string, bool) {
	expansion, ok := map[string]string{"gst": "git status", "ll": "ls -la"}[word]
	return expansion, ok
}

func TestAbbreviation_OnlyUnquotedCommandWord_IsExpanded(t *testing.T) {
	cases := map[string]string{
		"gst":                       "git status",
		"cat a | gst":               "cat a | git status",
		"cd /tmp && ll":             "cd /tmp && ls -la",
		"false || ll":               "false || ls -la",
		"echo hi; gst":              "echo hi; git status",
		`echo "hi \"there\"" | gst`: `echo "hi \"there\"" | git status`,
		"echo gst":                  "echo gst",
		"echo 'gst":                 "echo 'gst",
		"'gst'":                     "'gst'",
		`"gst"`:                     `"gst"`,
		`"a|b" gst`:                 `"a|b" gst`,
		`\gst`:                      `\gst`,
		"gst ":                      "gst ",
		"unknown":                   "unknown",
	}
	for text, want := range cases {
		got, expanded := newLineBuffer(text).withAbbreviationExpanded(testAbbreviations)
		if got.text() != want || expanded != (text != want) {
			t.Errorf("expand(%q) = %q, %v, want %q", text, got.text(), expanded, want)
		}
	}
}

func TestAbbreviation_SpaceEnterAndUndo(t *testing.T) {
	cfg := Config{AbbrevFunc: testAbbreviations}
	cases := map[string]string{
		"gst -s\r":                "git status -s",
		"ll\r":                    "ls -la",
		"gst " + keysUndo + "\r":  "gst",
		"echo gst \r":             "echo gst ",
		"gstx" + keysLeft + " \r": "gst x",
	}
	for keys, want := range cases {
		if got := typeLine(t, cfg, nil, keys); got != want {
			t.Errorf("keys %q: line = %q, want %q", keys, got, want)
		}
	}
}

func TestMoveRow_WideRunes_KeepsScreenColumn(t *testing.T) {
	b := newLineBuffer("ls | \n日本語\nsort")
	steps := []struct {
		delta, cursor int
		moved         bool
	}{
		{1, 14, false}, {-1, 8, true}, {-1, 4, true}, {-1, 4, false}, {1, 8, true}, {1, 14, true},
	}
	for i, step := range steps {
		if moved := b.moveRow(step.delta); moved != step.moved || b.cursor != step.cursor {
			t.Fatalf("step %d: cursor = %d, moved = %v, want %d, %v", i, b.cursor, moved, step.cursor, step.moved)
		}
	}
}
