package repl

import (
	"strings"

	"github.com/corrupt952/tbdsh/internal/textwidth"
)

func stringWidth(s string) int {
	return textwidth.String(StripANSI(s))
}

func truncateWidth(s string, limit int) string {
	var b strings.Builder
	w := 0
	for _, r := range s {
		w += textwidth.Rune(r)
		if w > limit {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
