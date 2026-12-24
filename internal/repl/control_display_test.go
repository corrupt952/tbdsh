package repl

import (
	"strings"
	"testing"
)

func TestPaste_ControlCharacters_AreShownVisiblyAndKept(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{})
	ty.press(keysPasteStart+"a\x1b[2J\x07\x7f\u009bb"+keysPasteEnd, func() {
		ty.screen.expect("pasted", 0, 17, "> a^[[2J^G^?<9b>b")
	})
	ty.press("\r", nil)
	ty.expectLine("a\x1b[2J\x07\x7f\u009bb")
	ty.screen.expect("submitted", 1, 0, "> a^[[2J^G^?<9b>b")
}

func TestPaint_CursorInsideControlCharacters_TracksColumns(t *testing.T) {
	ty := newTypist(t, 10, 10, Config{})
	ty.press(keysPasteStart+"abcdef\x1b\x1bgh"+keysPasteEnd+keysLeft+keysLeft+keysLeft, func() {
		ty.screen.expect("cursor on second escape", 1, 0, "> abcdef^[", "^[gh")
	})
	ty.expectLine("abcdef\x1b\x1bgh")
}

func TestHistoryText_ControlCharacters_AreShownVisibly(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{})
	ty.remember("echo \x1b[2Jx\ry")
	ty.press("ec", func() { ty.screen.expect("suggestion", 0, 4, "> echo ^[[2Jx^My") })
	ty.press(keysCtrlR, func() {
		if got := ty.screen.lines(); len(got) != 1 || !strings.HasSuffix(got[0], "echo ^[[2Jx^My") {
			t.Errorf("search row = %q", got)
		}
	})
	ty.press("\r", nil)
	ty.expectLine("echo \x1b[2Jx\ry")
}

func TestCompletionMenu_ControlCharacters_AreShownVisibly(t *testing.T) {
	cfg := Config{Complete: func(string, int) []Candidate {
		return []Candidate{{Value: "a\nb", Hint: "x\x1b[2J"}, {Value: "c\td"}}
	}}
	ty := newTypist(t, 40, 10, cfg)
	ty.press("\t", func() {
		ty.screen.expect("menu", 1, 3, "> a", "· b", "  a^Jb  x^[[2J", "  c d")
	})
	ty.expectLine("a\nb")
}

func TestDefaultPrompt_ControlCharactersInDirectory_AreShownVisibly(t *testing.T) {
	got := DefaultPrompt("/nonexistent/a\x1b[2J\nb", 0)
	if !strings.Contains(got, "/nonexistent/a^[[2J^Jb") {
		t.Errorf("prompt = %q", got)
	}
}
