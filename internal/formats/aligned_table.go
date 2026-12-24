package formats

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/corrupt952/tbdsh/internal/table"
	"github.com/corrupt952/tbdsh/internal/textwidth"
)

type tableHeaderSpan struct {
	name  string
	start int
	cell  int
}

func ParseAlignedTable(in *table.Table, rawInput string, args []string) (*table.Table, error) {
	rawHeaders := false
	for _, a := range args {
		switch a {
		case "--raw-headers":
			rawHeaders = true
		default:
			if strings.HasPrefix(a, "-") {
				return nil, fmt.Errorf("from-table: unknown flag %q", a)
			}
			return nil, fmt.Errorf("from-table: unexpected argument %q", a)
		}
	}

	text := rawInput
	if text == "" && in != nil && len(in.Cols) > 0 {
		var b strings.Builder
		col := &in.Cols[0]
		n := in.RowCount()
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(col.CellRawString(i))
		}
		text = b.String()
	}

	lines := splitTableLines(text)
	if len(lines) == 0 {
		return table.New(), nil
	}

	headers := parseTableHeaderLine(lines[0], lines[1:], rawHeaders)
	if len(headers) == 0 {
		return table.New(), nil
	}

	numCols := len(headers)
	dataLines := lines[1:]
	rows := make([][]string, 0, len(dataLines))
	for _, line := range dataLines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		row := sliceTableRow(line, headers)
		if len(row) < numCols {
			padded := make([]string, numCols)
			copy(padded, row)
			row = padded
		}
		rows = append(rows, row[:numCols])
	}

	out := table.New()
	colVals := make([]string, len(rows))
	for c := 0; c < numCols; c++ {
		for r := range rows {
			colVals[r] = rows[r][c]
		}
		typ, unit := inferTableColType(colVals)
		col := out.AddColWithUnit(headers[c].name, typ, unit)
		for _, v := range colVals {
			if v == "" && typ != table.ColStr {
				col.PushNull()
				continue
			}
			pushText(col, v)
		}
	}
	return out, nil
}

func splitTableLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	raw := strings.Split(text, "\n")
	var out []string
	started := false
	for _, line := range raw {
		if !started {
			if strings.TrimSpace(line) == "" {
				continue
			}
			started = true
		}
		out = append(out, line)
	}
	return out
}

func parseTableHeaderLine(line string, dataLines []string, rawHeaders bool) []tableHeaderSpan {
	var spans []tableHeaderSpan
	n := len(line)
	i := 0
	for i < n {
		for i < n && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		start := i
		end := i
		for i < n {
			if line[i] == '\t' {
				break
			}
			if line[i] == ' ' {
				j := i
				for j < n && line[j] == ' ' {
					j++
				}
				if j-i >= 2 {
					i = j
					break
				}
				singleSpaceSeparatesColumns := isVerticalSpaceGutter(line[:i], dataLines)
				if singleSpaceSeparatesColumns {
					i = j
					break
				}
				i = j
				end = i
				continue
			}
			i++
			end = i
		}
		raw := strings.TrimSpace(line[start:end])
		if raw == "" {
			continue
		}
		name := raw
		if !rawHeaders {
			name = normalizeTableHeader(raw)
		}
		spans = append(spans, tableHeaderSpan{
			name:  name,
			start: start,
			cell:  textwidth.String(line[:start]),
		})
	}

	seen := make(map[string]int, len(spans))
	for idx := range spans {
		base := spans[idx].name
		if base == "" {
			base = fmt.Sprintf("col_%d", idx+1)
			spans[idx].name = base
		}
		count := seen[base]
		seen[base] = count + 1
		if count > 0 {
			spans[idx].name = fmt.Sprintf("%s_%d", base, count+1)
		}
	}
	return spans
}

func normalizeTableHeader(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	b.Grow(len(s))
	lastUnderscore := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func sliceTableRow(line string, headers []tableHeaderSpan) []string {
	numCols := len(headers)
	if numCols == 1 {
		return []string{strings.TrimSpace(line)}
	}
	cells := make([]int, numCols)
	starts := make([]int, numCols)
	for i, h := range headers {
		cells[i], starts[i] = h.cell, h.start
	}
	for _, offsets := range [][]int{byteOffsets(line, cells), starts} {
		if len(line) > offsets[numCols-1] && offsetsAlign(line, offsets) {
			return sliceAt(line, offsets)
		}
	}
	return splitRowWhitespace(line, numCols)
}

func byteOffsets(line string, cells []int) []int {
	offsets := make([]int, len(cells))
	next, width := 0, 0
	for i, r := range line {
		for next < len(cells) && width >= cells[next] {
			offsets[next] = i
			next++
		}
		if unicode.IsControl(r) {
			width++
		} else {
			width += textwidth.Rune(r)
		}
	}
	for ; next < len(cells); next++ {
		offsets[next] = len(line) + cells[next] - width
	}
	return offsets
}

func sliceAt(line string, offsets []int) []string {
	row := make([]string, len(offsets))
	start := 0
	for i := range offsets {
		end := len(line)
		if i < len(offsets)-1 {
			end = offsets[i+1]
		}
		row[i] = strings.TrimSpace(line[start:end])
		start = end
	}
	return row
}

func offsetsAlign(line string, offsets []int) bool {
	for _, off := range offsets[1:] {
		if off <= 0 || off >= len(line) {
			return false
		}
		if !isBlankByte(line[off-1]) && !isBlankByte(line[off]) {
			return false
		}
	}
	return true
}

func isBlankByte(c byte) bool { return c == ' ' || c == '\t' }

func splitRowWhitespace(line string, numCols int) []string {
	row := make([]string, 0, numCols)
	n := len(line)
	i := 0
	for len(row) < numCols-1 {
		for i < n && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n && line[i] != ' ' && line[i] != '\t' {
			i++
		}
		row = append(row, line[start:i])
	}
	if i < n {
		rem := strings.TrimSpace(line[i:])
		if rem != "" || len(row) < numCols {
			row = append(row, rem)
		}
	}
	for len(row) < numCols {
		row = append(row, "")
	}
	return row
}

func inferTableColType(cells []string) (table.ColType, table.DisplayUnit) {
	var g typeGuess
	allBytes := true
	for _, s := range cells {
		if s == "" {
			continue
		}
		g.addText([]byte(s))
		if allBytes {
			_, allBytes = parseTableByteSize(s)
		}
		if g.isStr() && !allBytes {
			break
		}
	}
	typ := g.colType()
	if typ == table.ColStr && g.seen && allBytes {
		return table.ColI64, table.UnitBytes
	}
	return typ, table.UnitNone
}

func parseTableByteSize(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	last := s[len(s)-1]
	if last >= '0' && last <= '9' {
		return 0, false
	}
	return table.ParseByteSize(s)
}

func isVerticalSpaceGutter(headerPrefix string, dataLines []string) bool {
	cell := []int{textwidth.String(headerPrefix)}
	return blankInEveryRow(dataLines, func(line string) int { return byteOffsets(line, cell)[0] }) ||
		blankInEveryRow(dataLines, func(string) int { return len(headerPrefix) })
}

func blankInEveryRow(lines []string, offset func(string) int) bool {
	checked := false
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		checked = true
		if off := offset(line); off < len(line) && !isBlankByte(line[off]) {
			return false
		}
	}
	return checked
}
