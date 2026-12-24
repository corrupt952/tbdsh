package repl

import "testing"

func TestEditing_WideAndCombiningRunes_MoveByRune(t *testing.T) {
	cases := []struct {
		keys, want string
	}{
		{"日本語\x7f", "日本"},
		{"a🎉b" + keysLeft + "\x7f", "ab"},
		{"e\u0301" + keysLeft + "|", "e|\u0301"},
		{"e\u0301\x7f", "e"},
		{"日本" + keysLeft + keysLeft + "\x1b[3~", "本"},
		{"ab" + keysLeft + "\x14", "ab"},
	}
	for _, tc := range cases {
		if got := typeLine(t, Config{}, nil, tc.keys, "\r"); got != tc.want {
			t.Errorf("keys %q: line = %q, want %q", tc.keys, got, tc.want)
		}
	}
}

func TestPaint_EmojiAtRowEnd_WrapsAndTracksCursor(t *testing.T) {
	ty := newTypist(t, 10, 10, Config{})
	ty.press("abcdefg✅x", func() { ty.screen.expect("wrapped", 1, 3, "> abcdefg", "✅x") })
	ty.press("\r", nil)
	ty.expectLine("abcdefg✅x")
}

func TestPaint_DecomposedKana_TakesBaseWidth(t *testing.T) {
	ty := newTypist(t, 20, 10, Config{})
	ty.press("\u304b\u3099|"+keysLeft, func() { ty.screen.expect("cursor", 0, 4, "> \u304b\u3099|") })
	ty.press("\r", nil)
	ty.expectLine("\u304b\u3099|")
}
