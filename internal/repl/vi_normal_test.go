package repl

import "testing"

func viSession(t *testing.T, text string, cursor int) *lineSession {
	t.Helper()
	e, err := New(Config{NoHistory: true, ViMode: true})
	if err != nil {
		t.Fatal(err)
	}
	s := e.newLineSession()
	t.Cleanup(s.close)
	s.line = lineBuffer{runes: []rune(text), cursor: cursor}
	s.vi.mode = viNormal
	return s
}

func pressRunes(s *lineSession, keys string) {
	for _, r := range keys {
		s.handleKey(keyEvent{kind: keyRune, r: r})
	}
}

func TestViNormal_Motions_MoveCursor(t *testing.T) {
	cases := []struct {
		text string
		from int
		keys string
		want int
	}{
		{"  alpha beta gamma", 17, "0", 0},
		{"  alpha beta gamma", 0, "^", 2},
		{"  alpha beta gamma", 2, "w", 8},
		{"  alpha beta gamma", 8, "e", 11},
		{"  alpha beta gamma", 11, "b", 8},
		{"  alpha beta gamma", 8, "$", 17},
		{"  alpha beta gamma", 17, "h", 16},
		{"  alpha beta gamma", 17, "l", 17},
		{"a--b", 0, "w", 1},
		{"a--b", 3, "b", 1},
		{"alpha-beta-gamma", 0, "f-", 5},
		{"alpha-beta-gamma", 5, "tg", 10},
		{"alpha-beta-gamma", 10, "Fa", 9},
		{"alpha-beta-gamma", 9, "T-", 6},
		{"alpha-beta-gamma", 9, "fz", 9},
	}
	for _, tc := range cases {
		s := viSession(t, tc.text, tc.from)
		pressRunes(s, tc.keys)
		if s.line.cursor != tc.want || s.line.text() != tc.text {
			t.Errorf("%q from %d in %q: cursor = %d, want %d", tc.keys, tc.from, tc.text, s.line.cursor, tc.want)
		}
	}
}

func TestViNormal_Operators_EditLineAndKeepKill(t *testing.T) {
	const line = "one two-three four"
	cases := []struct {
		keys   string
		from   int
		text   string
		cursor int
		kill   string
		mode   viMode
	}{
		{"x", 1, "oe two-three four", 1, "n", viNormal},
		{"X", 1, "ne two-three four", 0, "o", viNormal},
		{"dw", 4, "one -three four", 4, "two", viNormal},
		{"dw", 0, "two-three four", 0, "one ", viNormal},
		{"d$", 4, "one ", 3, "two-three four", viNormal},
		{"D", 4, "one ", 3, "two-three four", viNormal},
		{"dd", 4, "", 0, line, viNormal},
		{"cw", 0, " two-three four", 0, "one", viInsert},
		{"c$", 4, "one ", 4, "two-three four", viInsert},
		{"C", 4, "one ", 4, "two-three four", viInsert},
		{"cc", 4, "", 0, line, viInsert},
		{"yw", 0, line, 0, "one ", viNormal},
		{"y$", 14, line, 14, "four", viNormal},
		{"yy", 4, line, 4, line, viNormal},
		{"df-", 0, "three four", 0, "one two-", viNormal},
		{"dt-", 4, "one -three four", 4, "two", viNormal},
		{"dF-", 9, "one tworee four", 7, "-th", viNormal},
		{"dT-", 9, "one two-ree four", 8, "th", viNormal},
		{"ct ", 4, "one  four", 4, "two-three", viInsert},
		{"yFo", 9, line, 6, "o-th", viNormal},
		{"dfz", 4, line, 4, "", viNormal},
		{"dz", 4, line, 4, "", viNormal},
		{"rZ", 4, "one Zwo-three four", 4, "", viNormal},
	}
	for _, tc := range cases {
		s := viSession(t, line, tc.from)
		pressRunes(s, tc.keys)
		if s.line.text() != tc.text || s.line.cursor != tc.cursor || s.editor.kills.latest() != tc.kill || s.vi.mode != tc.mode {
			t.Errorf("%q at %d: text %q cursor %d kill %q mode %d, want %q %d %q %d", tc.keys, tc.from,
				s.line.text(), s.line.cursor, s.editor.kills.latest(), s.vi.mode, tc.text, tc.cursor, tc.kill, tc.mode)
		}
	}
}

func TestViNormal_PasteUndoRedo(t *testing.T) {
	s := viSession(t, "one two three", 0)
	steps := []struct {
		keys, want string
		cursor     int
	}{
		{"dw", "two three", 0},
		{"p", "tone wo three", 4},
		{"u", "two three", 0},
		{"P", "one two three", 3},
		{"u", "two three", 0},
		{"u", "one two three", 0},
	}
	for _, step := range steps {
		pressRunes(s, step.keys)
		if s.line.text() != step.want || s.line.cursor != step.cursor {
			t.Fatalf("after %q: %q at %d, want %q at %d", step.keys, s.line.text(), s.line.cursor, step.want, step.cursor)
		}
	}
	s.handleKey(keyEvent{kind: keyCtrlR})
	if s.line.text() != "two three" {
		t.Fatalf("after redo: %q, want %q", s.line.text(), "two three")
	}
}

func TestViNormal_ModeChanges_PlaceCursor(t *testing.T) {
	for keys, want := range map[string]int{"i": 4, "a": 5, "I": 2, "A": 8} {
		s := viSession(t, "  ab cd ", 4)
		pressRunes(s, keys)
		if s.line.cursor != want || s.vi.mode != viInsert {
			t.Errorf("%q: cursor = %d mode = %d, want %d in insert mode", keys, s.line.cursor, s.vi.mode, want)
		}
	}
}

func TestViMode_TypedSession_ShowsModeAndEdits(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{ViMode: true})
	ty.press("hello world", func() { ty.screen.expect("insert", 0, 17, "[I] > hello world") })
	ty.press(keysEsc, func() { ty.screen.expect("normal", 0, 16, "[N] > hello world") })
	ty.press("0dw", func() { ty.screen.expect("deleted", 0, 6, "[N] > world") })
	ty.press("\r", nil)
	ty.expectLine("world")
	ty.screen.expect("submitted", 1, 0, "> world")
}

func TestViMode_HistoryAndSearchKeys(t *testing.T) {
	cfg := Config{ViMode: true}
	past := []string{"echo older", "echo newer"}
	if got := typeLine(t, cfg, past, keysEsc, "kk", "\r"); got != "echo older" {
		t.Errorf("kk = %q", got)
	}
	if got := typeLine(t, cfg, past, "x"+keysEsc, "kkjj", "\r"); got != "x" {
		t.Errorf("kkjj = %q", got)
	}
	if got := typeLine(t, cfg, past, keysEsc, "/old", "\r"); got != "echo older" {
		t.Errorf("/old = %q", got)
	}
}

func TestViMode_CtrlRInNormalMode_RedoesInsteadOfSearching(t *testing.T) {
	got := typeLine(t, Config{ViMode: true}, []string{"should not match"}, "alpha beta", keysEsc, "0dwu"+keysCtrlR, "\r")
	if got != "beta" {
		t.Fatalf("line = %q, want beta", got)
	}
}

func TestViMode_InterruptedMultilineInput_KeepsRowsAbove(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{ViMode: true})
	ty.screen.play("previous\r\n")
	ty.press("one"+keysAltEnter+"two"+keysEsc, nil)
	ty.press(keysCtrlC, func() { ty.screen.expect("interrupted", 3, 6, "previous", "[N] > one", "· tw^C", "[I] >") })
	ty.press("ok\r", nil)
	ty.expectLine("ok")
}

func TestSetViMode_Disabled_HidesIndicatorAndNormalMode(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{ViMode: true})
	ty.editor.SetViMode(false)
	ty.press("plain"+keysEsc, func() { ty.screen.expect("emacs", 0, 7, "> plain") })
	ty.press("0\r", nil)
	ty.expectLine("plain0")
}
