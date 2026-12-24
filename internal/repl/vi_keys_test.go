package repl

import (
	"io"
	"testing"
)

func TestViNormal_SpecialKeys_MoveAndRecall(t *testing.T) {
	cfg := Config{ViMode: true}
	const home, end = "\x1b[H", "\x1b[F"
	cases := []struct {
		keys, want string
	}{
		{home + "x", "bcd"},
		{home + end + "x", "abc"},
		{keysLeft + "x", "abd"},
		{home + keysRight + "x", "acd"},
		{keysRight + keysRight + "x", "abc"},
		{keysUp + "x", "olde"},
		{keysUp + keysDown + "x", "abc"},
		{"x" + keysUndo, "abcd"},
		{keysCtrlD + keysCtrlL + "\t" + "\x1b[3~" + "x", "abc"},
		{"q" + "Z" + "g" + "x", "abc"},
	}
	for _, tc := range cases {
		got := typeLine(t, cfg, []string{"older"}, "abcd", keysEsc, tc.keys, "\r")
		if got != tc.want {
			t.Errorf("keys %q: line = %q, want %q", tc.keys, got, tc.want)
		}
	}
}

func TestViNormal_CtrlDOnEmptyLine_EndsInput(t *testing.T) {
	ty := newTypist(t, 80, 10, Config{ViMode: true})
	ty.press(keysEsc, nil)
	ty.press(keysCtrlD, nil)
	ty.press("never", nil)
	if line, err := ty.readLine(); line != "" || err != io.EOF {
		t.Fatalf("readLine = %q, %v, want EOF", line, err)
	}
}

func TestViNormal_CommandsOnEmptyLine_ChangeNothing(t *testing.T) {
	for _, keys := range []string{"x", "X", "D", "dw", "dd", "rz", "e", "b", "$", "^", "0", "p", "P", "u", "fa", "dfa", "yy", "k", "j", "a", "I", "A", "cc", "C", "cw"} {
		ty := newTypist(t, 80, 10, Config{ViMode: true})
		ty.press(keysEsc, nil)
		ty.press(keys+"\r", nil)
		ty.expectLine("")
	}
}

func TestViNormal_PendingCommandWithSpecialKey_IsCanceled(t *testing.T) {
	cfg := Config{ViMode: true}
	for _, keys := range []string{"d" + keysUp + "x", "f" + keysEsc + "x", "r\rx", "d" + keysEsc + "x"} {
		if got := typeLine(t, cfg, []string{"older"}, "abcd", keysEsc, keys, "\r"); got != "abc" {
			t.Errorf("keys %q: line = %q, want abc", keys, got)
		}
	}
}

func TestViNormal_WordCommandsOnJapaneseAndPunctuation_UseRunes(t *testing.T) {
	cfg := Config{ViMode: true}
	cases := map[string]string{
		"0dw":   "--和風 end",
		"0cwX":  "X--和風 end",
		"0wdw":  "日本和風 end",
		"0wwdw": "日本--end",
		"$bx":   "日本--和風 nd",
		"0eax":  "日本x--和風 end",
		"0rX":   "X本--和風 end",
	}
	for keys, want := range cases {
		if got := typeLine(t, cfg, nil, "日本--和風 end", keysEsc, keys, "\r"); got != want {
			t.Errorf("keys %q: line = %q, want %q", keys, got, want)
		}
	}
}
