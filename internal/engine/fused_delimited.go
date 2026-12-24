package engine

import (
	"bytes"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

type fusedDelimited struct {
	delim byte
}

func (f fusedDelimited) readHeader(head []byte) ([]string, int, bool) {
	header, bodyStart, ok := formats.ParseDelimitedHeader(head, f.delim)
	if !ok || !f.acceptsChunk(head[:bodyStart]) || len(bytes.TrimSpace(head[bodyStart:])) == 0 {
		return nil, 0, false
	}
	return header, bodyStart, true
}

func (fusedDelimited) acceptsChunk(chunk []byte) bool {
	return bytes.IndexByte(chunk, '"') < 0
}

func (fusedDelimited) matchesRegularTypes(rows int, sampled, observed []classSet) bool {
	for slot, seen := range observed {
		typ := seen.colType()
		decidedLate := sampled[slot]&sawValue == 0
		if decidedLate && typ != table.ColStr {
			return false
		}
		widenedLate := typ == table.ColF64 && sampled[slot].colType() == table.ColI64
		if widenedLate && seen&sawNegativeZero != 0 {
			return false
		}
	}
	return true
}

func (f fusedDelimited) newRowReader(header []string, columns *fusedColumns) fusedRowReader {
	r := &delimitedRowReader{delim: f.delim}
	for i, name := range header {
		if slot, wanted := columns.index[name]; wanted {
			for len(r.slots) < i {
				r.slots = append(r.slots, -1)
			}
			r.slots = append(r.slots, slot)
		}
	}
	return r
}

type delimitedRowReader struct {
	delim byte
	slots []int
}

func (r *delimitedRowReader) readRow(line []byte, row *fusedRow) rowStatus {
	line = trimCarriageReturn(line)
	n := len(line)
	if n == 0 {
		return rowSkipped
	}
	if line[0] == '\r' {
		return rowUnsupported
	}
	delim := r.delim
	cells := row.cells
	start := 0
	for _, slot := range r.slots {
		end := start
		for end < n && line[end] != delim {
			end++
		}
		if slot >= 0 {
			c := &cells[slot]
			field := line[start:end]
			c.raw = field
			if len(field) == 0 {
				c.class = cellNull
			} else {
				c.class = cellText
			}
			c.filled = true
			row.filled = append(row.filled, slot)
		}
		if end == n {
			break
		}
		start = end + 1
	}
	return rowRead
}
