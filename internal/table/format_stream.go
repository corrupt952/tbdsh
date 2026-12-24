package table

import (
	"bufio"
	"io"

	"github.com/corrupt952/tbdsh/internal/textwidth"
)

const maxStreamColumnWidth = 40

type StreamPrinter struct {
	out      io.Writer
	color    bool
	rawUnits bool
	headers  []string
	widths   []int
}

func NewStreamPrinter(out io.Writer, color, rawUnits bool) *StreamPrinter {
	return &StreamPrinter{out: out, color: color, rawUnits: rawUnits}
}

func (p *StreamPrinter) Print(t *Table) error {
	if t.RowCount() == 0 {
		return nil
	}
	g := t.textGrid(t.RowCount(), p.rawUnits)
	w := bufio.NewWriter(p.out)
	startsTable := !equalStrings(p.headers, g.headers)
	if startsTable {
		p.headers, p.widths = g.headers, make([]int, len(g.headers))
	}
	p.widen(g)
	g.widths = p.widths
	if startsTable {
		writeStyled(w, p.color, ansiBold, func() { g.writeRow(w, g.headers) })
		_ = w.WriteByte('\n')
		writeStyled(w, p.color, ansiFaint, func() { g.writeRow(w, g.separator()) })
		_ = w.WriteByte('\n')
	}
	for _, row := range g.cells {
		g.writeRow(w, row)
		_ = w.WriteByte('\n')
	}
	return w.Flush()
}

func (p *StreamPrinter) widen(g textGrid) {
	last := len(g.widths) - 1
	for ci, width := range g.widths {
		header := textwidth.String(g.headers[ci])
		if width > maxStreamColumnWidth {
			width = maxStreamColumnWidth
		}
		if width < header || (ci == last && !g.right[ci]) {
			width = header
		}
		if width > p.widths[ci] {
			p.widths[ci] = width
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
