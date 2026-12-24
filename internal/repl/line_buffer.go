package repl

import (
	"unicode"

	"github.com/corrupt952/tbdsh/internal/textwidth"
)

type lineBuffer struct {
	runes  []rune
	cursor int
}

func newLineBuffer(text string) lineBuffer {
	runes := []rune(text)
	return lineBuffer{runes: runes, cursor: len(runes)}
}

func (b *lineBuffer) text() string {
	return string(b.runes)
}

func (b *lineBuffer) atEnd() bool {
	return b.cursor >= len(b.runes)
}

func (b *lineBuffer) cursorByte() int {
	return len(string(b.runes[:b.cursor]))
}

func (b *lineBuffer) replace(start, end int, inserted []rune) {
	out := make([]rune, 0, len(b.runes)-(end-start)+len(inserted))
	out = append(out, b.runes[:start]...)
	out = append(out, inserted...)
	b.runes = append(out, b.runes[end:]...)
	b.cursor = start + len(inserted)
}

func (b *lineBuffer) insert(inserted []rune) {
	b.replace(b.cursor, b.cursor, inserted)
}

func (b *lineBuffer) cut(start, end int) string {
	removed := string(b.runes[start:end])
	b.replace(start, end, nil)
	return removed
}

func (b *lineBuffer) equal(other lineBuffer) bool {
	if b.cursor != other.cursor || len(b.runes) != len(other.runes) {
		return false
	}
	for i := range b.runes {
		if b.runes[i] != other.runes[i] {
			return false
		}
	}
	return true
}

func (b *lineBuffer) rows() [][]rune {
	var rows [][]rune
	start := 0
	for i, r := range b.runes {
		if r == '\n' {
			rows = append(rows, b.runes[start:i])
			start = i + 1
		}
	}
	return append(rows, b.runes[start:])
}

func (b *lineBuffer) cursorRow() (row, offset int) {
	for _, r := range b.runes[:b.cursor] {
		if r == '\n' {
			row++
			offset = 0
		} else {
			offset++
		}
	}
	return row, offset
}

func (b *lineBuffer) moveRow(delta int) bool {
	rows := b.rows()
	row, offset := b.cursorRow()
	target := row + delta
	if target < 0 || target >= len(rows) {
		return false
	}
	limit := stringWidth(string(rows[row][:offset]))
	b.cursor = 0
	for _, r := range rows[:target] {
		b.cursor += len(r) + 1
	}
	width := 0
	for _, r := range rows[target] {
		width += textwidth.Rune(r)
		if width > limit {
			break
		}
		b.cursor++
	}
	return true
}

func isWordSeparator(r rune) bool {
	switch r {
	case ' ', '\t', '-', '_', '/', '.', '|':
		return true
	}
	return false
}

func isBetweenWords(r rune) bool {
	return unicode.IsSpace(r) || isWordSeparator(r)
}

func wordLeft(runes []rune, cursor int) int {
	for cursor > 0 && isBetweenWords(runes[cursor-1]) {
		cursor--
	}
	for cursor > 0 && !isBetweenWords(runes[cursor-1]) {
		cursor--
	}
	return cursor
}

func wordRight(runes []rune, cursor int) int {
	for cursor < len(runes) && !isBetweenWords(runes[cursor]) {
		cursor++
	}
	for cursor < len(runes) && isBetweenWords(runes[cursor]) {
		cursor++
	}
	return cursor
}
