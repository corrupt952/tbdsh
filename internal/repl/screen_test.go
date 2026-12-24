package repl

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
)

func TestVirtualTerminal_EraseAtLastColumn_RemovesLastGlyph(t *testing.T) {
	v := newVirtualTerminal(t, 5, 3)
	v.play("abcde\x1b[K")
	v.expect("erase while wrap is pending", 0, 4, "abcd")
	v.play("\x1b[Gabcdef")
	v.expect("next glyph wraps", 1, 1, "abcde", "f")
}

func TestVirtualTerminal_Resize_RewrapsSoftRowsOnly(t *testing.T) {
	v := newVirtualTerminal(t, 4, 6)
	v.play("abcdef\r\ngh")
	v.expect("before", 2, 2, "abcd", "ef", "gh")
	v.resize(3)
	v.expect("narrower", 2, 2, "abc", "def", "gh")
	v.resize(10)
	v.expect("wider", 1, 2, "abcdef", "gh")
}

func TestPaint_InputLongerThanWidth_KeepsRowsAboveAndTracksCursor(t *testing.T) {
	ty := newTypist(t, 10, 8, Config{})
	ty.screen.play("previous\r\n")
	ty.press("abcdefgh", func() { ty.screen.expect("fills the row", 2, 0, "previous", "> abcdefgh") })
	ty.press("i", func() { ty.screen.expect("wraps", 2, 1, "previous", "> abcdefgh", "i") })
	ty.press("jklmnopqrs", func() { ty.screen.expect("third row", 3, 1, "previous", "> abcdefgh", "ijklmnopqr", "s") })
	ty.press("\x01", func() { ty.screen.expect("cursor on the first row", 1, 2, "previous", "> abcdefgh", "ijklmnopqr", "s") })
	ty.press("X", func() {
		ty.screen.expect("insert shifts every row", 1, 3, "previous", "> Xabcdefg", "hijklmnopq", "rs")
	})
	ty.press("\x05", func() { ty.screen.expect("cursor on the last row", 3, 2, "previous", "> Xabcdefg", "hijklmnopq", "rs") })
	ty.press("\x15ok", func() { ty.screen.expect("shorter input clears old rows", 1, 4, "previous", "> ok") })
	ty.press("\r", nil)
	ty.expectLine("ok")
	ty.screen.expect("submitted", 2, 0, "previous", "> ok")
}

func TestPaint_WideRuneAtRowEnd_WrapsWholeRune(t *testing.T) {
	ty := newTypist(t, 10, 8, Config{})
	ty.press("abcdefg日本", func() { ty.screen.expect("wide rune does not fit", 1, 4, "> abcdefg", "日本") })
	ty.press(keysLeft+keysLeft, func() { ty.screen.expect("cursor on the wrapped rune", 1, 0, "> abcdefg", "日本") })
	ty.press("x", func() { ty.screen.expect("fills the last cell", 1, 0, "> abcdefgx", "日本") })
	ty.press("\x7f\x7f", func() { ty.screen.expect("wide rune moves back", 0, 8, "> abcdef日", "本") })
	ty.press("\r", nil)
	ty.expectLine("abcdef日本")
	ty.screen.expect("submitted", 2, 0, "> abcdef日", "本")
}

func TestPaint_StaleGlyphInFrontOfWrappedWideRune_IsErased(t *testing.T) {
	ty := newTypist(t, 10, 8, Config{})
	ty.press("abcdefghij", nil)
	ty.press("\x02\x02\x02\x04日", func() { ty.screen.expect("replaced", 1, 2, "> abcdefg", "日ij") })
	ty.expectLine("abcdefg日ij")
}

func TestPaint_MultilineInput_CountsWrappedRowsOfEveryLine(t *testing.T) {
	ty := newTypist(t, 10, 12, Config{})
	ty.screen.play("previous\r\n")
	ty.press("abcdefghij"+keysAltEnter+"klmnopqrst"+keysAltEnter+"uv", func() {
		ty.screen.expect("typed", 5, 4, "previous", "> abcdefgh", "ij", "· klmnopqr", "st", "· uv")
	})
	ty.press(keysUp, func() {
		ty.screen.expect("up one line", 3, 4, "previous", "> abcdefgh", "ij", "· klmnopqr", "st", "· uv")
	})
	ty.press("ZZ", func() {
		ty.screen.expect("edit the middle line", 3, 6, "previous", "> abcdefgh", "ij", "· klZZmnop", "qrst", "· uv")
	})
	ty.press("\r", nil)
	ty.expectLine("abcdefghij\nklZZmnopqrst\nuv")
	ty.screen.expect("submitted", 6, 0, "previous", "> abcdefgh", "ij", "· klZZmnop", "qrst", "· uv")
}

func TestPaint_LineFillingRowBeforeNewline_LeavesCellForCursor(t *testing.T) {
	ty := newTypist(t, 10, 8, Config{})
	ty.press("abcdefgh"+keysAltEnter+"xy", func() { ty.screen.expect("typed", 2, 4, "> abcdefgh", "", "· xy") })
	ty.press(keysUp+"\x06\x06\x06\x06\x06\x06", func() { ty.screen.expect("end of the full line", 1, 0, "> abcdefgh", "", "· xy") })
	ty.press("\r", nil)
	ty.expectLine("abcdefgh\nxy")
	ty.screen.expect("submitted", 2, 0, "> abcdefgh", "· xy")
}

func TestPaint_TabInInput_OccupiesColumnsUpToNextStop(t *testing.T) {
	ty := newTypist(t, 12, 8, Config{})
	ty.press(keysPasteStart+"a\tb\tcd"+keysPasteEnd, func() { ty.screen.expect("pasted", 1, 6, "> a     b", "    cd") })
	ty.press("e", func() { ty.screen.expect("redrawn", 1, 7, "> a     b", "    cde") })
	ty.expectLine("a\tb\tcde")
}

func TestPaint_GhostTextLongerThanRow_IsClearedWhenItNoLongerMatches(t *testing.T) {
	ty := newTypist(t, 10, 8, Config{})
	ty.remember("echo one two three")
	ty.press("echo", func() { ty.screen.expect("ghost wraps", 0, 6, "> echo one", " two three") })
	ty.press(" ", func() { ty.screen.expect("ghost still matches", 0, 7, "> echo one", " two three") })
	ty.press("x", func() { ty.screen.expect("ghost gone", 0, 8, "> echo x") })
	ty.press("\r", nil)
	ty.expectLine("echo x")
	ty.screen.expect("submitted", 1, 0, "> echo x")
}

func TestPaint_CompletionMenuUnderWrappedInput_IsDrawnBelowLastRow(t *testing.T) {
	complete := func(string, int) []Candidate {
		return []Candidate{{Value: "first", Hint: "a long hint"}, {Value: "second"}}
	}
	ty := newTypist(t, 10, 10, Config{Complete: complete})
	ty.screen.play("previous\r\n")
	ty.press("abcdefghij ", nil)
	ty.press("\t", func() {
		ty.screen.expect("menu", 2, 8, "previous", "> abcdefgh", "ij first", "  first", "  second")
	})
	ty.press("\t", func() {
		ty.screen.expect("next candidate", 2, 9, "previous", "> abcdefgh", "ij second", "  first", "  second")
	})
	ty.press(keysEsc, func() { ty.screen.expect("cancelled", 2, 3, "previous", "> abcdefgh", "ij") })
	ty.expectLine("abcdefghij ")
}

func TestPaint_RightPrompt_IsShownOnlyWhileFirstRowHasRoom(t *testing.T) {
	ty := newTypist(t, 16, 8, Config{RightPromptFunc: func() string { return "[ok]" }})
	ty.press("abcdef", func() { ty.screen.expect("room for the prompt", 0, 8, "> abcdef    [ok]") })
	ty.press("g", func() { ty.screen.expect("no room", 0, 9, "> abcdefg") })
	ty.press("\x7f"+keysAltEnter+"xy", func() { ty.screen.expect("second line", 1, 4, "> abcdef    [ok]", "· xy") })
	ty.press("z", func() { ty.screen.expect("redrawn", 1, 5, "> abcdef    [ok]", "· xyz") })
	ty.expectLine("abcdef\nxyz")
}

func TestPaint_WidthChange_RedrawsFromTopOfInput(t *testing.T) {
	ty := newTypist(t, 20, 10, Config{RightPromptFunc: func() string { return "[ok]" }})
	ty.screen.play("prev\r\n")
	ty.press("abcdefgh"+keysAltEnter+"ijklmnopqrstuvwxyz", func() {
		ty.screen.expect("typed", 3, 0, "prev", "> abcdefgh      [ok]", "· ijklmnopqrstuvwxyz")
		ty.screen.resize(8)
	})
	ty.press("0", func() {
		ty.screen.expect("narrower", 5, 5, "prev", "> abcdef", "gh", "· ijklmn", "opqrstuv", "wxyz0")
		ty.screen.resize(30)
	})
	ty.press("1", func() {
		ty.screen.expect("wider", 2, 22, "prev", "> abcdefgh                [ok]", "· ijklmnopqrstuvwxyz01")
	})
	ty.expectLine("abcdefgh\nijklmnopqrstuvwxyz01")
}

func TestPaint_ResizeSignalWithoutTyping_Redraws(t *testing.T) {
	ty := newTypist(t, 20, 10, Config{})
	ty.screen.play("prev\r\n")
	s := ty.editor.newLineSession()
	defer s.close()
	s.line = newLineBuffer("abcdefghijklmnop")
	s.beginPrompt()
	ty.playOutput()
	ty.screen.expect("first", 1, 18, "prev", "> abcdefghijklmnop")

	ty.screen.resize(9)
	s.resized <- os.Interrupt
	s.renderIfStale()
	ty.playOutput()
	ty.screen.expect("resized", 3, 0, "prev", "> abcdefg", "hijklmnop")
}

func TestPaint_InputAtBottomOfScreen_ScrollsWithoutRepeatingRows(t *testing.T) {
	ty := newTypist(t, 10, 4, Config{})
	ty.screen.play("one\r\ntwo\r\nthree\r\n")
	ty.press("abcdefghijklmnopqrstu", nil)
	ty.press("v", func() {
		ty.screen.expect("scrolled", 5, 4, "one", "two", "three", "> abcdefgh", "ijklmnopqr", "stuv")
	})
	ty.press("\r", nil)
	ty.expectLine("abcdefghijklmnopqrstuv")
	ty.screen.expect("submitted", 6, 0, "one", "two", "three", "> abcdefgh", "ijklmnopqr", "stuv")
}

func TestPaint_InterruptedWrappedInput_LeavesOnlyMark(t *testing.T) {
	ty := newTypist(t, 10, 8, Config{})
	ty.screen.play("previous\r\n")
	ty.press("abcdefghijklmnopqrstuv"+keysUp, nil)
	ty.press(keysCtrlC, func() { ty.screen.expect("interrupted", 2, 2, "previous", "^C", ">") })
	ty.press(keysCtrlD, nil)
	_, _ = ty.readLine()
}

func TestPaint_RandomEditsAtNarrowWidths_MatchDrawingFromScratch(t *testing.T) {
	tokens := []string{
		"a", "bc", " ", "日", "本語", "echo", "one ", "\x1b[200~x\ty\x1b[201~", keysAltEnter, keysAltEnter,
		keysLeft, keysLeft, keysRight, keysUp, keysDown, "\x01", "\x05", "\x7f", "\x7f", "\x04",
		"\x0b", "\x15", keysCtrlW, keysCtrlY, keysAltY, keysUndo, "\t", "\t", keysShiftTab, keysCtrlR, keysCtrlG,
	}
	complete := func(line string, _ int) []Candidate {
		return []Candidate{{Value: "日本語", Hint: "kanji"}, {Value: "second-value"}, {Value: "3"}}[:len(line)%4]
	}
	for seed := int64(0); seed < 1500; seed++ {
		rng := rand.New(rand.NewSource(seed))
		cfg := Config{Complete: complete, ViMode: seed%4 == 0}
		if seed%2 == 0 {
			cfg.RightPromptFunc = func() string { return "[ok]" }
		}
		ty := newTypist(t, 6+rng.Intn(25), 60, cfg)
		ty.remember("echo one two three four five", "one\ntwo three four five six")
		ty.screen.play("$\r\n")
		for i := 5 + rng.Intn(25); i > 0; i-- {
			keys := tokens[rng.Intn(len(tokens))]
			if rng.Intn(6) == 0 {
				ty.press(keysCtrlG, func() { ty.screen.resize(6 + rng.Intn(25)) })
			}
			ty.press(keys, nil)
		}
		var edited string
		ty.press(keysLeft, func() {
			row, col := ty.screen.cursorCell()
			edited = fmt.Sprintf("%d,%d\n%s", row, col, strings.Join(ty.screen.lines(), "\n"))
		})
		ty.press(keysCtrlL, func() {
			row, col := ty.screen.cursorCell()
			fresh := fmt.Sprintf("%d,%d\n%s", row+1, col, strings.Join(append([]string{"$"}, ty.screen.lines()...), "\n"))
			if edited != fresh {
				t.Errorf("seed %d width %d\nafter edits:\n%s\ndrawn from scratch:\n%s", seed, ty.screen.width, edited, fresh)
			}
		})
		_, _ = ty.readLine()
		ty.close()
		if t.Failed() {
			return
		}
	}
}
