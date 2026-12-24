package repl

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/textwidth"
)

const (
	fallbackColumns     = 80
	tabStop             = 8
	rightPromptMinSpace = 4
)

type screen struct {
	out     *os.File
	size    func() (width, height int, err error)
	painted int
	cursor  screenCursor
}

type screenCursor struct {
	above      []string
	before     string
	next       rune
	rightOfTop string
}

func (s *screen) columns() int {
	width, _, err := s.size()
	if err != nil || width <= 0 {
		return fallbackColumns
	}
	return width
}

func (s *screen) write(text string) {
	_, _ = s.out.WriteString(text)
}

func (s *screen) paint(rows []string, rightPrompt string, cursor screenCursor) {
	width := s.columns()
	f := frame{width: width}
	f.out.WriteString(s.toTop(width))
	for i, row := range rows {
		if i > 0 {
			f.newline()
		}
		f.text(row)
		f.forcePendingWrap()
		if i < len(rows)-1 {
			f.out.WriteString(ansiEraseRight)
		} else {
			f.out.WriteString(ansiEraseBelow)
		}
		if i == 0 {
			cursor.rightOfTop = f.alignRight(rightPrompt)
		}
	}

	row, col := cursor.paintedAt(width)
	f.out.WriteString(ansiCursorUp(f.row-row) + "\r" + ansiCursorRight(col))
	s.write(f.out.String())
	s.painted = width
	s.cursor = cursor
}

func (s *screen) toTop(width int) string {
	row := 0
	if s.painted > 0 {
		if width == s.painted {
			row, _ = s.cursor.paintedAt(width)
		} else {
			row = s.cursor.rowAfterTerminalReflow(width)
		}
	}
	return ansiCursorUp(row) + "\r"
}

func (s *screen) erase() {
	s.write(s.toTop(s.columns()) + ansiEraseBelow)
	s.painted = 0
}

func (s *screen) clearTerminal() {
	s.write(ansiClearScreen)
	s.painted = 0
}

func (s *screen) leave(note string) {
	s.write(note + "\r\n" + ansiEraseBelow)
	s.painted = 0
}

func (s *screen) commit(rows []string) {
	s.erase()
	f := frame{width: s.columns()}
	for _, row := range rows {
		f.text(row)
		f.newline()
	}
	s.write(f.out.String())
}

func (c screenCursor) paintedAt(width int) (row, col int) {
	f := &frame{width: width}
	for _, line := range c.above {
		f.text(line)
		f.forcePendingWrap()
		f.newline()
	}
	return c.endOf(f)
}

func (c screenCursor) rowAfterTerminalReflow(width int) int {
	f := &frame{width: width}
	for i, line := range c.above {
		f.text(line)
		if i == 0 {
			f.text(c.rightOfTop)
		}
		f.newline()
	}
	row, _ := c.endOf(f)
	return row
}

func (c screenCursor) endOf(f *frame) (row, col int) {
	f.text(c.before)
	if f.col >= f.width || f.col+textwidth.Rune(c.next) > f.width {
		return f.row + 1, 0
	}
	return f.row, f.col
}

type frame struct {
	out        strings.Builder
	width      int
	row, col   int
	lineColumn int
}

func (f *frame) text(s string) {
	for len(s) > 0 {
		if n := escapeLength(s); n > 0 {
			f.out.WriteString(s[:n])
			s = s[n:]
			continue
		}
		r, size := utf8.DecodeRuneInString(s)
		switch r {
		case '\n':
			f.newline()
		case '\t':
			f.tab()
		default:
			f.glyph(s[:size], textwidth.Rune(r))
		}
		s = s[size:]
	}
}

func (f *frame) glyph(s string, width int) {
	if width > 0 && f.col > 0 && f.col+width > f.width {
		if f.col < f.width {
			f.out.WriteString(ansiEraseRight)
		}
		f.row++
		f.col = 0
	}
	f.out.WriteString(s)
	f.col += width
	f.lineColumn += width
}

func (f *frame) tab() {
	f.glyph(" ", 1)
	for f.lineColumn%tabStop != 0 {
		f.glyph(" ", 1)
	}
}

func (f *frame) newline() {
	f.out.WriteString("\r\n")
	f.row++
	f.col = 0
	f.lineColumn = 0
}

func (f *frame) forcePendingWrap() {
	if f.col < f.width {
		return
	}
	f.out.WriteString(" \r")
	f.row++
	f.col = 0
}

func (f *frame) alignRight(s string) string {
	space := f.width - f.col - stringWidth(s)
	if s == "" || f.row > 0 || space < rightPromptMinSpace {
		return ""
	}
	f.out.WriteString(ansiSaveCursor + ansiCursorToColumn(f.col+space) + s + ansiRestoreCursor)
	return strings.Repeat(" ", space) + s
}
