package engine

import "bytes"

type fusedLTSV struct {
	headerlessFormat
}

func (fusedLTSV) matchesRegularTypes(rows int, sampled, observed []classSet) bool { return true }

func (fusedLTSV) newRowReader(header []string, columns *fusedColumns) fusedRowReader {
	return &ltsvRowReader{columns: columns}
}

type ltsvRowReader struct {
	columns          *fusedColumns
	expectedPrefixes [][]byte
	expectedSlots    []int
	learned          bool
}

func (r *ltsvRowReader) readRow(line []byte, row *fusedRow) rowStatus {
	line = trimCarriageReturn(line)
	if len(line) == 0 {
		return rowSkipped
	}
	if r.learned && len(r.expectedPrefixes) > 0 {
		if status, ok := r.readRowFast(line, row); ok {
			return status
		}
		row.reset()
	}
	return r.readRowSlow(line, row)
}

func (r *ltsvRowReader) readRowFast(rest []byte, row *fusedRow) (rowStatus, bool) {
	prefixes := r.expectedPrefixes
	slots := r.expectedSlots
	lastIdx := len(prefixes) - 1
	hasValue := false
	cells := row.cells
	for fi, pfx := range prefixes {
		pLen := len(pfx)
		if len(rest) < pLen || !bytes.Equal(rest[:pLen], pfx) {
			return rowSkipped, false
		}
		rest = rest[pLen:]
		end := 0
		for end < len(rest) && rest[end] != '\t' {
			end++
		}
		if fi < lastIdx {
			if end == len(rest) {
				return rowSkipped, false
			}
		} else if end < len(rest) {
			return rowSkipped, false
		}
		text := rest[:end]
		if len(text) > 0 {
			hasValue = true
		}
		if slot := slots[fi]; slot >= 0 {
			c := &cells[slot]
			c.raw = text
			if len(text) == 0 {
				c.class = cellNull
			} else {
				c.class = cellText
			}
			c.filled = true
			row.filled = append(row.filled, slot)
		}
		if fi < lastIdx {
			rest = rest[end+1:]
		}
	}
	if !hasValue {
		return rowSkipped, true
	}
	return rowRead, true
}

func (r *ltsvRowReader) readRowSlow(line []byte, row *fusedRow) rowStatus {
	rest := line
	knownColumns := len(r.columns.names)
	hasValue := false
	learn := !r.learned
	var prefixes [][]byte
	var slots []int
	seenDuplicate := false

	for more := len(rest) > 0; more; {
		field := rest
		tab := bytes.IndexByte(rest, '\t')
		if more = tab >= 0; more {
			field, rest = rest[:tab], rest[tab+1:]
		}
		colon := bytes.IndexByte(field, ':')
		if colon <= 0 {
			learn = false
			continue
		}
		text := field[colon+1:]
		hasValue = hasValue || len(text) > 0
		slot := r.columns.slotOf(field[:colon])
		if slot >= 0 {
			c, repeated := row.cell(slot)
			if repeated {
				seenDuplicate = true
			}
			c.setText(text)
		}
		if learn {
			pfx := make([]byte, colon+1)
			copy(pfx, field[:colon+1])
			prefixes = append(prefixes, pfx)
			slots = append(slots, slot)
		}
	}
	if !hasValue {
		r.columns.truncate(knownColumns)
		return rowSkipped
	}
	if learn && !seenDuplicate && len(prefixes) > 0 && allDistinctPrefixes(prefixes) {
		r.expectedPrefixes = prefixes
		r.expectedSlots = slots
		r.learned = true
	}
	return rowRead
}

func allDistinctPrefixes(prefixes [][]byte) bool {
	for i := 0; i < len(prefixes); i++ {
		for j := i + 1; j < len(prefixes); j++ {
			if bytes.Equal(prefixes[i], prefixes[j]) {
				return false
			}
		}
	}
	return true
}
