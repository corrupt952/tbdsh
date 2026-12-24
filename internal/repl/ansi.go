package repl

import (
	"fmt"
	"strings"
)

const (
	ansiReset        = "\x1b[0m"
	ansiDim          = "\x1b[90m"
	ansiRed          = "\x1b[31m"
	ansiGreen        = "\x1b[32m"
	ansiYellow       = "\x1b[33m"
	ansiMagenta      = "\x1b[35m"
	ansiCyan         = "\x1b[36m"
	ansiBrightCyan   = "\x1b[96m"
	ansiBrightYellow = "\x1b[93m"
	ansiBoldMagenta  = "\x1b[1;35m"
	ansiBrightWhite  = "\x1b[1;97m"
	ansiReverse      = "\x1b[7m"

	ansiEraseRight    = "\x1b[K"
	ansiEraseBelow    = "\x1b[J"
	ansiClearScreen   = "\x1b[2J\x1b[H"
	ansiSaveCursor    = "\x1b7"
	ansiRestoreCursor = "\x1b8"
	ansiEnablePaste   = "\x1b[?2004h"
	ansiDisablePaste  = "\x1b[?2004l"
)

func ansiCursorUp(rows int) string {
	if rows <= 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[%dA", rows)
}

func ansiCursorRight(cols int) string {
	if cols <= 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[%dC", cols)
}

func ansiCursorToColumn(col int) string {
	return fmt.Sprintf("\x1b[%dG", col+1)
}

func escapeLength(s string) int {
	switch {
	case strings.HasPrefix(s, "\x1b["):
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
		return len(s)
	case strings.HasPrefix(s, "\x1b]"):
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if strings.HasPrefix(s[i:], "\x1b\\") {
				return i + 2
			}
		}
		return len(s)
	}
	return 0
}

func stripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		if n := escapeLength(s); n > 0 {
			s = s[n:]
			continue
		}
		b.WriteByte(s[0])
		s = s[1:]
	}
	return b.String()
}
