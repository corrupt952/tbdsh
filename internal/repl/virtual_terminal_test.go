package repl

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/textwidth"
)

type terminalCell struct {
	text string
	tail bool
}

type terminalRow struct {
	cells   []terminalCell
	wrapped bool
}

type terminalCursor struct {
	row, col int
	pending  bool
}

type virtualTerminal struct {
	t             *testing.T
	width, height int
	scrollback    []terminalRow
	rows          []terminalRow
	cursor        terminalCursor
	saved         terminalCursor
}

func newVirtualTerminal(t *testing.T, width, height int) *virtualTerminal {
	t.Helper()
	v := &virtualTerminal{t: t, width: width, height: height}
	for i := 0; i < height; i++ {
		v.rows = append(v.rows, v.blankRow())
	}
	return v
}

func (v *virtualTerminal) blankRow() terminalRow {
	return terminalRow{cells: make([]terminalCell, v.width)}
}

func (v *virtualTerminal) Write(data []byte) (int, error) {
	v.play(string(data))
	return len(data), nil
}

func (v *virtualTerminal) play(s string) {
	v.t.Helper()
	for len(s) > 0 {
		if s[0] == 0x1b {
			s = s[v.playEscape(s):]
			continue
		}
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		switch {
		case r == '\r':
			v.moveTo(v.cursor.row, 0)
		case r == '\n':
			v.lineFeed()
		case r == '\t':
			v.moveTo(v.cursor.row, (v.cursor.col/8+1)*8)
		case r < 0x20 || r == 0x7f:
			v.t.Fatalf("unexpected control character %U", r)
		default:
			v.print(r)
		}
	}
}

func (v *virtualTerminal) playEscape(s string) int {
	v.t.Helper()
	if len(s) < 2 {
		v.t.Fatalf("truncated escape sequence %q", s)
	}
	switch s[1] {
	case '7':
		v.saved = v.cursor
		return 2
	case '8':
		v.cursor = v.saved
		return 2
	case ']':
		end := strings.IndexByte(s, 0x07)
		if end < 0 {
			v.t.Fatalf("unterminated OSC sequence %q", s)
		}
		return end + 1
	case '[':
		end := 2
		for end < len(s) && (s[end] < 0x40 || s[end] > 0x7e) {
			end++
		}
		if end == len(s) {
			v.t.Fatalf("unterminated CSI sequence %q", s)
		}
		v.playCSI(s[2:end], s[end])
		return end + 1
	}
	v.t.Fatalf("unsupported escape sequence %q", s[:2])
	return 0
}

func (v *virtualTerminal) playCSI(params string, final byte) {
	v.t.Helper()
	count := 1
	if n, err := strconv.Atoi(params); err == nil && n > 0 {
		count = n
	}
	switch final {
	case 'm':
	case 'h', 'l':
		if params != "?2004" {
			v.t.Fatalf("unsupported mode %q", params)
		}
	case 'A':
		v.moveTo(v.cursor.row-count, v.cursor.col)
	case 'B':
		v.moveTo(v.cursor.row+count, v.cursor.col)
	case 'C':
		v.moveTo(v.cursor.row, v.cursor.col+count)
	case 'D':
		v.moveTo(v.cursor.row, v.cursor.col-count)
	case 'G':
		v.moveTo(v.cursor.row, count-1)
	case 'H':
		v.moveTo(0, 0)
	case 'K':
		v.eraseRight()
	case 'J':
		v.eraseDown(params)
	default:
		v.t.Fatalf("unsupported CSI %q%c", params, final)
	}
}

func (v *virtualTerminal) moveTo(row, col int) {
	v.cursor = terminalCursor{row: clampInt(row, 0, v.height-1), col: clampInt(col, 0, v.width-1)}
}

func clampInt(n, low, high int) int {
	if n < low {
		return low
	}
	if n > high {
		return high
	}
	return n
}

func (v *virtualTerminal) lineFeed() {
	v.cursor.pending = false
	if v.cursor.row < v.height-1 {
		v.cursor.row++
		return
	}
	v.scrollback = append(v.scrollback, v.rows[0])
	v.rows = append(append([]terminalRow(nil), v.rows[1:]...), v.blankRow())
}

func (v *virtualTerminal) print(r rune) {
	w := textwidth.Rune(r)
	if w == 0 {
		col := v.cursor.col
		if !v.cursor.pending {
			col--
		}
		if col >= 0 {
			if v.rows[v.cursor.row].cells[col].tail {
				col--
			}
			v.rows[v.cursor.row].cells[col].text += string(r)
		}
		return
	}
	if v.cursor.pending || v.cursor.col+w > v.width {
		v.rows[v.cursor.row].wrapped = true
		v.lineFeed()
		v.cursor.col = 0
	}
	cells := v.rows[v.cursor.row].cells
	v.detachWide(cells, v.cursor.col)
	v.detachWide(cells, v.cursor.col+w)
	cells[v.cursor.col] = terminalCell{text: string(r)}
	if w == 2 {
		cells[v.cursor.col+1] = terminalCell{tail: true}
	}
	v.cursor.col += w
	if v.cursor.col >= v.width {
		v.cursor.col = v.width - 1
		v.cursor.pending = true
	}
}

func (v *virtualTerminal) detachWide(cells []terminalCell, col int) {
	if col > 0 && col < len(cells) && cells[col].tail {
		cells[col-1] = terminalCell{}
		cells[col] = terminalCell{}
	}
}

func (v *virtualTerminal) eraseRight() {
	row := &v.rows[v.cursor.row]
	v.detachWide(row.cells, v.cursor.col)
	for col := v.cursor.col; col < v.width; col++ {
		row.cells[col] = terminalCell{}
	}
	row.wrapped = false
}

func (v *virtualTerminal) eraseDown(params string) {
	from := v.cursor.row + 1
	if params == "2" {
		from = 0
	} else {
		v.eraseRight()
	}
	for row := from; row < v.height; row++ {
		v.rows[row] = v.blankRow()
	}
}

func (v *virtualTerminal) resize(width int) {
	if width == v.width {
		return
	}
	history := append(append([]terminalRow(nil), v.scrollback...), v.rows...)
	cursorRow := len(v.scrollback) + v.cursor.row
	cursorCol := v.cursor.col
	if v.cursor.pending {
		cursorCol++
	}
	last := cursorRow
	for i := range history {
		if i > last && rowText(history[i]) != "" {
			last = i
		}
	}

	v.width = width
	var reflowed []terminalRow
	newRow, newCol := 0, 0
	for start := 0; start <= last; {
		end := start
		for end < last && history[end].wrapped {
			end++
		}
		var line []terminalCell
		cursorOffset := -1
		for i := start; i <= end; i++ {
			cells := history[i].cells
			if i < end {
				for len(cells) > 0 && cells[len(cells)-1] == (terminalCell{}) && startsWide(history[i+1]) {
					cells = cells[:len(cells)-1]
				}
			}
			if i == cursorRow {
				cursorOffset = len(line) + cursorCol
			}
			line = append(line, cells...)
		}
		for len(line) > 0 && line[len(line)-1] == (terminalCell{}) {
			line = line[:len(line)-1]
		}
		rows, row, col := v.wrapCells(line, cursorOffset)
		if cursorOffset >= 0 {
			newRow, newCol = len(reflowed)+row, col
		}
		reflowed = append(reflowed, rows...)
		start = end + 1
	}

	for len(reflowed) < v.height {
		reflowed = append(reflowed, v.blankRow())
	}
	top := len(reflowed) - v.height
	if newRow < top {
		top = newRow
	}
	if bottom := top + v.height; bottom < len(reflowed) {
		reflowed = reflowed[:bottom]
	}
	v.scrollback = append([]terminalRow(nil), reflowed[:top]...)
	v.rows = append([]terminalRow(nil), reflowed[top:]...)
	v.moveTo(newRow-top, newCol)
}

func startsWide(row terminalRow) bool {
	return len(row.cells) > 1 && row.cells[1].tail
}

func (v *virtualTerminal) wrapCells(line []terminalCell, cursorOffset int) (rows []terminalRow, cursorRow, cursorCol int) {
	current := v.blankRow()
	col := 0
	wrap := func() {
		current.wrapped = true
		rows = append(rows, current)
		current = v.blankRow()
		col = 0
	}
	for i := 0; i < len(line); i++ {
		w := 1
		if i+1 < len(line) && line[i+1].tail {
			w = 2
		}
		if col+w > v.width {
			wrap()
		}
		if cursorOffset == i || (w == 2 && cursorOffset == i+1) {
			cursorRow, cursorCol = len(rows), col
		}
		copy(current.cells[col:], line[i:i+w])
		col += w
		i += w - 1
	}
	for offset := len(line); offset <= cursorOffset; offset++ {
		if col >= v.width {
			wrap()
		}
		cursorRow, cursorCol = len(rows), col
		col++
	}
	return append(rows, current), cursorRow, cursorCol
}

func rowText(row terminalRow) string {
	var b strings.Builder
	for _, cell := range row.cells {
		if cell.tail {
			continue
		}
		if cell.text == "" {
			b.WriteByte(' ')
			continue
		}
		b.WriteString(cell.text)
	}
	return strings.TrimRight(b.String(), " ")
}

func (v *virtualTerminal) lines() []string {
	var out []string
	for _, row := range v.scrollback {
		out = append(out, rowText(row))
	}
	for _, row := range v.rows {
		out = append(out, rowText(row))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func (v *virtualTerminal) cursorCell() (row, col int) {
	return len(v.scrollback) + v.cursor.row, v.cursor.col
}

func (v *virtualTerminal) expect(label string, wantRow, wantCol int, want ...string) {
	v.t.Helper()
	got := v.lines()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		v.t.Errorf("%s: screen mismatch\ngot:\n%s\nwant:\n%s", label, quoteLines(got), quoteLines(want))
	}
	if row, col := v.cursorCell(); row != wantRow || col != wantCol {
		v.t.Errorf("%s: cursor at row %d col %d, want row %d col %d", label, row, col, wantRow, wantCol)
	}
}

func quoteLines(lines []string) string {
	quoted := make([]string, len(lines))
	for i, line := range lines {
		quoted[i] = strconv.Quote(line)
	}
	return strings.Join(quoted, "\n")
}
