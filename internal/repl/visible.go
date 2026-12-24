package repl

import (
	"fmt"
	"strings"
	"unicode"
)

func showControls(text string) string {
	return replaceControls(text, "\n\t")
}

var inlineSpaces = strings.NewReplacer("\t", " ")

func showControlsInline(text string) string {
	return replaceControls(inlineSpaces.Replace(text), "")
}

func replaceControls(text, kept string) string {
	hidden := func(r rune) bool { return unicode.IsControl(r) && !strings.ContainsRune(kept, r) }
	if strings.IndexFunc(text, hidden) < 0 {
		return text
	}
	var b strings.Builder
	for _, r := range text {
		switch {
		case !hidden(r):
			b.WriteRune(r)
		case r < 0x20:
			b.WriteString("^" + string(r+'@'))
		case r == 0x7f:
			b.WriteString("^?")
		default:
			fmt.Fprintf(&b, "<%02x>", r)
		}
	}
	return b.String()
}
