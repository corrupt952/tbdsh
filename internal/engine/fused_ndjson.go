package engine

import (
	"bytes"
	"encoding/binary"
	"math/bits"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

type fusedNDJSON struct {
	headerlessFormat
}

func (fusedNDJSON) matchesRegularTypes(rows int, sampled, observed []classSet) bool {
	if rows < 2 {
		return false
	}
	for _, seen := range observed {
		holdsNumbers := seen&(sawInt|sawFloat) != 0
		if holdsNumbers && seen.colType() == table.ColStr {
			return false
		}
	}
	return true
}

func (fusedNDJSON) newRowReader(header []string, columns *fusedColumns) fusedRowReader {
	return &ndjsonRowReader{columns: columns}
}

type ndjsonRowReader struct {
	columns       *fusedColumns
	keyBuf        []byte
	discarded     fusedCell
	expectedKeys  [][]byte
	expectedSlots []int
	learned       bool
}

func (r *ndjsonRowReader) readRow(line []byte, row *fusedRow) rowStatus {
	line = trimJSONLine(line)
	n := len(line)
	if n == 0 {
		return rowSkipped
	}
	if line[0] != '{' || line[n-1] != '}' {
		return rowUnsupported
	}
	i := 1
	if i < n && (line[i] == ' ' || line[i] == '\t') {
		i = skipBlanks(line, i)
	}
	if i == n-1 {
		return rowWithoutColumns
	}
	learn := !r.learned
	fieldIdx := 0
	for {
		key, next, ok := scanJSONString(line, i, &r.keyBuf)
		if !ok {
			return rowUnsupported
		}
		i = next
		if i < n && (line[i] == ' ' || line[i] == '\t') {
			i = skipBlanks(line, i)
		}
		if i >= n || line[i] != ':' {
			return rowUnsupported
		}
		i++
		if i < n && (line[i] == ' ' || line[i] == '\t') {
			i = skipBlanks(line, i)
		}

		var slot int
		if fieldIdx < len(r.expectedKeys) && bytes.Equal(key, r.expectedKeys[fieldIdx]) {
			slot = r.expectedSlots[fieldIdx]
		} else {
			slot = r.columns.slotOf(key)
			if learn {
				kCopy := append([]byte(nil), key...)
				r.expectedKeys = append(r.expectedKeys, kCopy)
				r.expectedSlots = append(r.expectedSlots, slot)
			}
		}
		fieldIdx++

		if slot >= 0 {
			c, repeated := row.cell(slot)
			if repeated {
				return rowUnsupported
			}
			i, ok = c.readJSON(line, i)
		} else {
			i, ok = r.skipJSONValue(line, i)
		}
		if !ok {
			return rowUnsupported
		}
		if i < n && (line[i] == ' ' || line[i] == '\t') {
			i = skipBlanks(line, i)
		}
		if i == n-1 {
			if learn {
				r.learned = true
			}
			return rowRead
		}
		if i >= n || line[i] != ',' {
			return rowUnsupported
		}
		i++
		if i < n && (line[i] == ' ' || line[i] == '\t') {
			i = skipBlanks(line, i)
		}
	}
}

func (r *ndjsonRowReader) skipJSONValue(line []byte, i int) (int, bool) {
	n := len(line)
	if i >= n {
		return 0, false
	}
	switch line[i] {
	case '"':
		end := plainJSONTextEnd(line, i+1)
		if end < n && line[end] == '"' {
			return end + 1, true
		}
		_, next, ok := formats.ScanJSONStringFast(line, i, r.discarded.scratch)
		return next, ok
	case '{', '[':
		return formats.SkipJSONNested(line, i)
	case 't':
		return i + 4, i+4 <= n && line[i+1] == 'r' && line[i+2] == 'u' && line[i+3] == 'e'
	case 'f':
		return i + 5, i+5 <= n && line[i+1] == 'a' && line[i+2] == 'l' && line[i+3] == 's' && line[i+4] == 'e'
	case 'n':
		return i + 4, i+4 <= n && line[i+1] == 'u' && line[i+2] == 'l' && line[i+3] == 'l'
	}
	next := i
	if line[next] == '-' {
		next++
	}
	digits := 0
	dots := 0
	simple := true
	for next < n {
		b := line[next]
		if b == ',' || b == '}' || b == ' ' || b == '\t' {
			break
		}
		if b >= '0' && b <= '9' {
			digits++
		} else if b == '.' && dots == 0 {
			dots++
		} else {
			simple = false
		}
		next++
	}
	if simple && digits > 0 && digits <= 15 {
		return next, true
	}
	return r.discarded.readJSON(line, i)
}

func trimJSONLine(line []byte) []byte {
	end := len(line)
	for end > 0 && (line[end-1] == ' ' || line[end-1] == '\t' || line[end-1] == '\r') {
		end--
	}
	line = line[:end]
	if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
		return line[skipBlanks(line, 0):]
	}
	return line
}

func skipBlanks(line []byte, i int) int {
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}

func (c *fusedCell) readJSON(line []byte, i int) (next int, ok bool) {
	n := len(line)
	if i >= n {
		return 0, false
	}
	switch line[i] {
	case '"':
		c.class = cellStr
		c.raw, next, ok = scanJSONString(line, i, &c.scratch)
		return next, ok
	case '{', '[':
		next, ok = formats.SkipJSONNested(line, i)
		if ok {
			c.class, c.raw = cellStr, line[i:next]
		}
		return next, ok
	case 't':
		c.class, c.b = cellBool, true
		return i + 4, i+4 <= n && line[i+1] == 'r' && line[i+2] == 'u' && line[i+3] == 'e'
	case 'f':
		c.class, c.b = cellBool, false
		return i + 5, i+5 <= n && line[i+1] == 'a' && line[i+2] == 'l' && line[i+3] == 's' && line[i+4] == 'e'
	case 'n':
		c.class = cellNull
		return i + 4, i+4 <= n && line[i+1] == 'u' && line[i+2] == 'l' && line[i+3] == 'l'
	}
	next = i
	neg := false
	if line[next] == '-' {
		neg = true
		next++
	}
	var iv int64
	digits := 0
	isFloat := false
	pureInt := true
	for next < n {
		b := line[next]
		if b == ',' || b == '}' || b == ' ' || b == '\t' {
			break
		}
		if b >= '0' && b <= '9' {
			digits++
			if pureInt && digits <= 18 {
				iv = iv*10 + int64(b-'0')
			} else {
				pureInt = false
			}
		} else {
			pureInt = false
			if b == '.' || b == 'e' || b == 'E' {
				isFloat = true
			}
		}
		next++
	}
	if pureInt && digits > 0 {
		if neg {
			iv = -iv
		}
		c.class = cellInt
		c.i64 = iv
		return next, true
	}
	if !isFloat {
		if c.i64, ok = formats.ParseInt64(line[i:next]); ok {
			c.class = cellInt
			return next, true
		}
	}
	c.class = cellFloat
	c.f64, ok = formats.ParseFloat64(line[i:next])
	return next, ok
}

func scanJSONString(line []byte, start int, buf *[]byte) ([]byte, int, bool) {
	if start < len(line) && line[start] == '"' {
		end := plainJSONTextEnd(line, start+1)
		if end < len(line) && line[end] == '"' {
			return line[start+1 : end], end + 1, true
		}
	}
	text, next, ok := formats.ScanJSONStringFast(line, start, *buf)
	if ok {
		*buf = text
	}
	return text, next, ok
}

func plainJSONTextEnd(line []byte, i int) int {
	for ; i+8 <= len(line); i += 8 {
		if special := jsonSpecialBytes(binary.LittleEndian.Uint64(line[i:])); special != 0 {
			return i + bits.TrailingZeros64(special)/8
		}
	}
	for i < len(line) && line[i] != '"' && line[i] != '\\' && line[i] >= ' ' {
		i++
	}
	return i
}

const (
	eachByteLow  = 0x0101010101010101
	eachByteHigh = 0x8080808080808080
)

func jsonSpecialBytes(word uint64) uint64 {
	quote := word ^ eachByteLow*'"'
	backslash := word ^ eachByteLow*'\\'
	return ((quote-eachByteLow)&^quote |
		(backslash-eachByteLow)&^backslash |
		(word-eachByteLow*' ')&^word) & eachByteHigh
}
