package table

import (
	"bufio"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/textwidth"
)

const (
	ansiBold  = "\x1b[1m"
	ansiFaint = "\x1b[2m"
	ansiReset = "\x1b[0m"
)

type textGrid struct {
	headers []string
	cells   [][]string
	widths  []int
	right   []bool
}

func (t *Table) textGrid(limit int, rawUnits bool) textGrid {
	g := textGrid{
		headers: make([]string, len(t.Cols)),
		cells:   make([][]string, limit),
		widths:  make([]int, len(t.Cols)),
		right:   make([]bool, len(t.Cols)),
	}
	for i := range t.Cols {
		g.headers[i] = sanitizeCellDisplay(t.Cols[i].Name)
		g.widths[i] = textwidth.String(g.headers[i])
		g.right[i] = isRightAligned(&t.Cols[i])
	}
	for r := 0; r < limit; r++ {
		row := make([]string, len(t.Cols))
		for ci := range t.Cols {
			s := sanitizeCellDisplay(cellText(&t.Cols[ci], r, rawUnits))
			row[ci] = s
			if l := textwidth.String(s); l > g.widths[ci] {
				g.widths[ci] = l
			}
		}
		g.cells[r] = row
	}
	return g
}

func (g textGrid) writeRow(w *bufio.Writer, row []string) {
	for ci, s := range row {
		if ci > 0 {
			_, _ = w.WriteString("  ")
		}
		writeAligned(w, s, g.widths[ci], g.right[ci])
	}
}

func (g textGrid) separator() []string {
	row := make([]string, len(g.widths))
	for ci, width := range g.widths {
		row[ci] = strings.Repeat("─", width)
	}
	return row
}

func writeStyled(w *bufio.Writer, color bool, style string, write func()) {
	if color {
		_, _ = w.WriteString(style)
	}
	write()
	if color {
		_, _ = w.WriteString(ansiReset)
	}
}

func (t *Table) printTable(w *bufio.Writer, limit, total int, colorTTY, rawUnits bool) error {
	if len(t.Cols) == 0 {
		return nil
	}
	g := t.textGrid(limit, rawUnits)

	writeStyled(w, colorTTY, ansiBold, func() { g.writeRow(w, g.headers) })
	_ = w.WriteByte('\n')
	writeStyled(w, colorTTY, ansiFaint, func() { g.writeRow(w, g.separator()) })
	_ = w.WriteByte('\n')

	for _, row := range g.cells {
		g.writeRow(w, row)
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
	}

	var err error
	if limit < total {
		writeStyled(w, colorTTY, ansiFaint, func() {
			_, err = fmt.Fprintf(w, "... (showing %d of %d rows)\n", limit, total)
		})
	}
	return err
}

func writeAligned(w *bufio.Writer, s string, width int, right bool) {
	pad := width - textwidth.String(s)
	if pad < 0 {
		pad = 0
	}
	if right {
		_, _ = w.WriteString(strings.Repeat(" ", pad))
		_, _ = w.WriteString(s)
	} else {
		_, _ = w.WriteString(s)
		_, _ = w.WriteString(strings.Repeat(" ", pad))
	}
}

func sanitizeCellDisplay(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\x1b':
			i = escapeSequenceEnd(s, i)
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			b.WriteString("↵")
		case '\n':
			b.WriteString("↵")
		case '\t':
			b.WriteByte(' ')
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if !unicode.IsControl(r) {
				b.WriteString(s[i : i+size])
			}
			i += size - 1
		}
	}
	return b.String()
}

func escapeSequenceEnd(s string, i int) int {
	if i+1 >= len(s) {
		return i
	}
	switch s[i+1] {
	case '[':
		i += 2
		for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
			i++
		}
	case ']':
		for i += 2; i < len(s); i++ {
			if s[i] == '\x07' {
				break
			}
			if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
				return i + 1
			}
		}
	}
	return i
}
