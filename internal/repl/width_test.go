package repl

import "testing"

func TestStringWidth_EscapeSequences_AreIgnored(t *testing.T) {
	cases := map[string]int{
		"":                               0,
		"hello":                          5,
		"ab日本cd":                         8,
		"\x1b[32mhello\x1b[0m":           5,
		"\x1b[36m漢字\x1b[0m!":             5,
		"\x1b[36m~/日本語/dir\x1b[0m 🚀":     15,
		"\x1b]133;B\x07ok\x1b]7;x\x1b\\": 2,
	}
	for s, want := range cases {
		if got := stringWidth(s); got != want {
			t.Errorf("stringWidth(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestTruncateWidth_WideRuneOverLimit_IsDropped(t *testing.T) {
	if got := truncateWidth("a日本", 4); got != "a日" {
		t.Fatalf("truncateWidth = %q, want %q", got, "a日")
	}
}
