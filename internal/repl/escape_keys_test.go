package repl

import "testing"

func TestViMode_KeyTypedRightAfterEsc_IsNotDropped(t *testing.T) {
	cfg := Config{ViMode: true}
	cases := map[string]string{
		"one two\x1b0x":     "ne two",
		"one two\x1bqx":     "one tw",
		"one two\x1b$x":     "one tw",
		"one two\x1b\x1bbx": "one wo",
		"one two\x1b\x1b0x": "ne two",
		"abc\x1bI日\x1b0x":   "abc",
	}
	for keys, want := range cases {
		if got := typeLine(t, cfg, nil, keys, "\r"); got != want {
			t.Errorf("keys %q: line = %q, want %q", keys, got, want)
		}
	}
}

func TestViNormal_AltCombination_IsReadAsEscThenKey(t *testing.T) {
	cfg := Config{ViMode: true}
	cases := map[string]string{
		"\x1bbx": "one wo",
		"\x1bdd": "",
		"\x1b\r": "one two",
	}
	for keys, want := range cases {
		if got := typeLine(t, cfg, nil, "one two", keysEsc, keys, "\r"); got != want {
			t.Errorf("keys %q: line = %q, want %q", keys, got, want)
		}
	}
}

func TestViInsert_BoundAltKey_KeepsItsBinding(t *testing.T) {
	if got := typeLine(t, Config{ViMode: true}, nil, "one two\x1bbX", "\r"); got != "one Xtwo" {
		t.Fatalf("line = %q, want %q", got, "one Xtwo")
	}
}

func TestViNormal_EscThenCtrlCTogether_Interrupts(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{ViMode: true})
	ty.press("old\x1b"+keysCtrlC, nil)
	ty.press("new\r", nil)
	ty.expectLine("new")
}

func TestReverseSearch_KeyTypedRightAfterEsc_IsApplied(t *testing.T) {
	got := typeLine(t, Config{}, []string{"echo old"}, "abc"+keysCtrlR+"old", "\x1bX", "\r")
	if got != "abcX" {
		t.Fatalf("line = %q, want abcX", got)
	}
}

func TestCompletionMenu_KeyTypedRightAfterEsc_IsApplied(t *testing.T) {
	cfg := Config{Complete: func(string, int) []Candidate { return []Candidate{{Value: "one"}, {Value: "two"}} }}
	if got := typeLine(t, cfg, nil, "x o", "\t", "\x1bZ", "\r"); got != "x oZ" {
		t.Fatalf("line = %q, want %q", got, "x oZ")
	}
}

func TestInsert_UnboundAltKey_IsIgnored(t *testing.T) {
	if got := typeLine(t, Config{}, nil, "ab\x1bqc", "\r"); got != "abc" {
		t.Fatalf("line = %q, want abc", got)
	}
}

func TestNextKey_SplitSequences_AreReassembled(t *testing.T) {
	cases := []struct {
		steps []string
		want  string
	}{
		{[]string{"ab", "\x1b[", "D", "X\r"}, "aXb"},
		{[]string{"ab", "\x1b[200~p", "q\x1b[2", "01~", "\r"}, "abpq"},
		{[]string{"a", "\xe3", "\x81", "\x82", "\r"}, "aあ"},
		{[]string{"a\xff\xfeb\r"}, "a��b"},
		{[]string{keysPasteStart + "a\xffb" + keysPasteEnd + "\r"}, "a�b"},
	}
	for _, tc := range cases {
		if got := typeLine(t, Config{}, nil, tc.steps...); got != tc.want {
			t.Errorf("steps %q: line = %q, want %q", tc.steps, got, tc.want)
		}
	}
}
