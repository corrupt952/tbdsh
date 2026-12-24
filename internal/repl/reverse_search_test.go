package repl

import (
	"strings"
	"testing"
)

func newSearchTypist(t *testing.T) *typist {
	t.Helper()
	ty := newTypist(t, 100, 10, Config{CurrentDirFunc: func() string { return "/here" }})
	for _, entry := range []HistoryEntry{
		{Command: "git switch -c feat/old", Dir: "/other", DurationMs: 20},
		{Command: "git switch main", Dir: "/here", ExitCode: 1, DurationMs: 340},
		{Command: "git switch -c feat/ok", Dir: "/here", DurationMs: 1200, Rows: 12, HasRows: true},
	} {
		ty.editor.AddHistoryRecord(entry)
	}
	return ty
}

func TestReverseSearch_CtrlRAgain_CyclesMatchesAndEnterSubmits(t *testing.T) {
	ty := newSearchTypist(t)
	ty.press(keysCtrlR+"gsw", func() {
		row := "(reverse-i-search)`gsw`: ✓ 1.2s 12r [here] (1/3) git switch -c feat/ok"
		ty.screen.expect("best match", 0, len([]rune(row)), row)
	})
	ty.press(keysCtrlR, func() {
		row := "(reverse-i-search)`gsw`: ✗1 340ms [here] (2/3) git switch main"
		ty.screen.expect("next match", 0, len([]rune(row)), row)
	})
	ty.press("\r", nil)
	ty.expectLine("git switch main")
	ty.screen.expect("submitted", 1, 0, "> git switch main")
}

func TestReverseSearch_Filters_NarrowMatchesAndTabKeepsEditing(t *testing.T) {
	ty := newSearchTypist(t)
	ty.press(keysCtrlR+"gsw"+keysCtrlD+keysCtrlO, func() {
		row := "(reverse-i-search [ok] [dir])`gsw`: ✓ 1.2s 12r [here] git switch -c feat/ok"
		ty.screen.expect("filtered", 0, len([]rune(row)), row)
	})
	ty.press("\t #ok\r", nil)
	ty.expectLine("git switch -c feat/ok #ok")
}

func TestReverseSearch_DurationFilter_CyclesThresholds(t *testing.T) {
	ty := newSearchTypist(t)
	expectRow := func(want string) func() {
		return func() {
			if got := ty.screen.lines()[0]; !strings.HasPrefix(got, want) {
				t.Errorf("row = %q, want prefix %q", got, want)
			}
		}
	}
	ty.press(keysCtrlR+"switch"+keysCtrlT, expectRow("(reverse-i-search [>=100ms])`switch`: ✓ 1.2s 12r [here] (1/2)"))
	ty.press(keysAltT, expectRow("(reverse-i-search [>=1s])`switch`: ✓ 1.2s 12r [here] git switch"))
	ty.press(keysCtrlT, expectRow("(reverse-i-search)`switch`: ✓ 1.2s 12r [here] (1/3)"))
	ty.press("\r", nil)
	ty.expectLine("git switch -c feat/ok")
}

func TestReverseSearch_Esc_KeepsOriginalInput(t *testing.T) {
	ty := newSearchTypist(t)
	ty.press("keep"+keysCtrlR+"gsw", nil)
	ty.press(keysEsc, func() { ty.screen.expect("cancelled", 0, 6, "> keep") })
	ty.press("\r", nil)
	ty.expectLine("keep")
}

func TestReverseSearch_EscThenEnterTogether_SubmitsOriginalInput(t *testing.T) {
	if got := typeLine(t, Config{}, []string{"git status"}, "keep"+keysCtrlR+"git", "\x1b\r"); got != "keep" {
		t.Fatalf("line = %q, want keep", got)
	}
}

func TestReverseSearch_MultilineMatchSubmitted_IsDrawnRowByRow(t *testing.T) {
	ty := newTypist(t, 40, 10, Config{})
	ty.remember("echo one\necho two")
	ty.press(keysCtrlR+"one\r", nil)
	ty.expectLine("echo one\necho two")
	ty.screen.expect("submitted", 2, 0, "> echo one", "· echo two")
}

func TestReverseSearch_RowWiderThanTerminal_IsTruncated(t *testing.T) {
	ty := newTypist(t, 30, 10, Config{})
	ty.remember("echo 日本語日本語")
	ty.press(keysCtrlR+"ec", func() {
		ty.screen.expect("truncated", 0, 29, "(reverse-i-search)`ec`: ✓ ech")
	})
	ty.press(keysCtrlG, func() { ty.screen.expect("back to the prompt", 0, 2, ">") })
	ty.press(keysCtrlD, nil)
	_, _ = ty.readLine()
}
