package repl

import (
	"strings"
	"testing"
)

func testHighlighter() highlighter {
	return newHighlighter(Config{
		Operators:     []string{"where", "select", "from-json"},
		Builtins:      []string{"cd", "where"},
		Keywords:      []string{"while", "[[", "]]"},
		CommandExists: func(name string) bool { return name == "grep" || name == "false" },
		IsUnitLiteral: func(text string) bool { return text == "100MiB" },
	})
}

func TestHighlight_TokenKinds_AreColored(t *testing.T) {
	cases := []struct {
		line, color, token string
	}{
		{"where x", ansiBoldMagenta, "where"},
		{"ls | from-json", ansiBoldMagenta, "from-json"},
		{"cd /tmp", ansiCyan, "cd"},
		{"while x", ansiCyan, "while"},
		{"[[ x", ansiCyan, "[["},
		{"grep x", ansiGreen, "grep"},
		{"boguscmd", ansiRed, "boguscmd"},
		{"! false", ansiBrightWhite, "!"},
		{"! false", ansiGreen, "false"},
		{"grep -v", ansiMagenta, "-v"},
		{`grep "foo bar"`, ansiYellow, `"foo bar"`},
		{`grep "a \" b" c`, ansiYellow, `"a \" b"`},
		{"grep 'open", ansiYellow, "'open"},
		{"select @prod-db", ansiBrightYellow, "@prod-db"},
		{"select 100MiB", ansiBrightCyan, "100MiB"},
		{"grep x\nwhere y", ansiBoldMagenta, "where"},
	}
	for _, tc := range cases {
		if got := testHighlighter().highlight(tc.line); !strings.Contains(got, tc.color+tc.token+ansiReset) {
			t.Errorf("highlight(%q) = %q, want %q in %q", tc.line, got, tc.token, tc.color)
		}
	}
}

func TestHighlight_RedirectSymbols_AreOneToken(t *testing.T) {
	for _, symbol := range []string{"<<<", "<<-", "<<", "&>", "2>>", "&>>", "1>&2", ">&2", "1>>", "1>", "2>&1", "|", "&&"} {
		got := testHighlighter().highlight("grep hi " + symbol + " where")
		if !strings.Contains(got, ansiBrightWhite+symbol+ansiReset) || strings.Contains(got, ansiRed) {
			t.Errorf("highlight of %q = %q", symbol, got)
		}
	}
}

func TestHighlight_Colors_DoNotChangeText(t *testing.T) {
	line := "where -v \"日本\" | grep 'a\nb' > out; x 3µs &"
	if got := stripANSI(testHighlighter().highlight(line)); got != line {
		t.Fatalf("text = %q, want %q", got, line)
	}
}

func TestHighlight_NothingConfigured_ColorsOnlyByCommandLookup(t *testing.T) {
	cfg := Config{CommandExists: func(string) bool { return false }}
	h := newHighlighter(cfg.withDefaults())
	if got, want := h.highlight("where 100MiB"), ansiRed+"where"+ansiReset+" 100MiB"; got != want {
		t.Fatalf("highlight = %q, want %q", got, want)
	}
}
