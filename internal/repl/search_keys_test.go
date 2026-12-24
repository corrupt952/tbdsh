package repl

import "testing"

func TestReverseSearch_EndingKeys_LeaveTheExpectedLine(t *testing.T) {
	history := []string{"echo old"}
	cases := map[string]string{
		"old" + keysCtrlG:    "typed",
		"old" + keysCtrlC:    "",
		"old" + keysAltEnter: "typed",
		"zzz\r":              "typed",
		"old\x01":            "echo old",
		"old" + keysRight:    "echo old",
		"日本\x7f\x7fold\r":    "echo old",
	}
	for keys, want := range cases {
		ty := newTypist(t, 80, 10, Config{})
		ty.remember(history...)
		ty.press("typed"+keysCtrlR, nil)
		ty.press(keys, nil)
		ty.press("\r", nil)
		line, err := ty.readLine()
		if err != nil {
			t.Fatalf("keys %q: %v", keys, err)
		}
		if line != want {
			t.Errorf("keys %q: line = %q, want %q", keys, line, want)
		}
	}
}

func TestReverseSearch_Paste_ExtendsQuery(t *testing.T) {
	got := typeLine(t, Config{}, []string{"echo old", "echo new"}, keysCtrlR, keysPasteStart+"ol\nd"+keysPasteEnd, "\r")
	if got != "echo old" {
		t.Fatalf("line = %q", got)
	}
}
