package formats

import (
	"bytes"
	"runtime"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/table"
)

type ndjsonValKind uint8

const (
	njvNull ndjsonValKind = iota
	njvBool
	njvI64
	njvF64
	njvStr
)

func (cb *colBuf) pushValCap(kind ndjsonValKind, bv bool, iv int64, fv float64, text []byte, estRows int) (fits bool) {
	if kind == njvNull {
		cb.pushNull()
		return true
	}
	if !cb.decided {
		switch kind {
		case njvBool:
			cb.initTypeCap(table.ColBool, estRows)
		case njvI64:
			cb.initTypeCap(table.ColI64, estRows)
		case njvF64:
			cb.initTypeCap(table.ColF64, estRows)
		case njvStr:
			cb.initTypeCap(table.ColStr, estRows)
		}
	}
	switch {
	case cb.typ == table.ColStr:
		cb.strData = append(cb.strData, text...)
		cb.strOff = append(cb.strOff, uint32(len(cb.strData)))
	case cb.typ == table.ColBool && kind == njvBool:
		cb.b = append(cb.b, bv)
	case cb.typ == table.ColI64 && kind == njvI64:
		cb.i64 = append(cb.i64, iv)
	case cb.typ == table.ColI64 && kind == njvF64:
		cb.promoteI64ToF64()
		cb.f64 = append(cb.f64, fv)
	case cb.typ == table.ColF64 && kind == njvF64:
		cb.f64 = append(cb.f64, fv)
	case cb.typ == table.ColF64 && kind == njvI64:
		cb.f64 = append(cb.f64, float64(iv))
	default:
		cb.pushNull()
		return false
	}
	cb.rows++
	return true
}

func hexDigitVal(b byte) (rune, bool) {
	switch {
	case b >= '0' && b <= '9':
		return rune(b - '0'), true
	case b >= 'a' && b <= 'f':
		return rune(b-'a') + 10, true
	case b >= 'A' && b <= 'F':
		return rune(b-'A') + 10, true
	}
	return 0, false
}

func parseHex4(b []byte) (rune, bool) {
	if len(b) < 4 {
		return 0, false
	}
	h0, ok0 := hexDigitVal(b[0])
	h1, ok1 := hexDigitVal(b[1])
	h2, ok2 := hexDigitVal(b[2])
	h3, ok3 := hexDigitVal(b[3])
	if !ok0 || !ok1 || !ok2 || !ok3 {
		return 0, false
	}
	return (h0 << 12) | (h1 << 8) | (h2 << 4) | h3, true
}

func ScanJSONStringFast(line []byte, start int, dst []byte) ([]byte, int, bool) {
	n := len(line)
	if start >= n || line[start] != '"' {
		return nil, 0, false
	}
	i := start + 1
	vStart := i
	hasEsc := false
	for i < n {
		c := line[i]
		if c == '"' {
			if !hasEsc {
				return line[vStart:i], i + 1, true
			}
			return dst, i + 1, true
		}
		if c == '\\' {
			if !hasEsc {
				hasEsc = true
				dst = append(dst[:0], line[vStart:i]...)
			}
			i++
			if i >= n {
				return nil, 0, false
			}
			switch line[i] {
			case '"', '\\', '/':
				dst = append(dst, line[i])
				i++
			case 'b':
				dst = append(dst, '\b')
				i++
			case 'f':
				dst = append(dst, '\f')
				i++
			case 'n':
				dst = append(dst, '\n')
				i++
			case 'r':
				dst = append(dst, '\r')
				i++
			case 't':
				dst = append(dst, '\t')
				i++
			case 'u':
				if i+5 > n {
					return nil, 0, false
				}
				r1, ok := parseHex4(line[i+1 : i+5])
				if !ok {
					return nil, 0, false
				}
				i += 5
				if utf16.IsSurrogate(r1) {
					if r1 >= 0xD800 && r1 <= 0xDBFF && i+6 <= n && line[i] == '\\' && line[i+1] == 'u' {
						r2, ok := parseHex4(line[i+2 : i+6])
						if ok && r2 >= 0xDC00 && r2 <= 0xDFFF {
							r := utf16.DecodeRune(r1, r2)
							var tmp [utf8.UTFMax]byte
							k := utf8.EncodeRune(tmp[:], r)
							dst = append(dst, tmp[:k]...)
							i += 6
							continue
						}
					}
					dst = append(dst, "\xef\xbf\xbd"...)
					continue
				}
				var tmp [utf8.UTFMax]byte
				k := utf8.EncodeRune(tmp[:], r1)
				dst = append(dst, tmp[:k]...)
			default:
				return nil, 0, false
			}
			continue
		}
		if c < 0x20 {
			return nil, 0, false
		}
		if hasEsc {
			dst = append(dst, c)
		}
		i++
	}
	return nil, 0, false
}

func scanJSONStringReusing(line []byte, start int, decodeBuf *[]byte) ([]byte, int, bool) {
	text, next, ok := ScanJSONStringFast(line, start, *decodeBuf)
	rawLength := next - start - len(`""`)
	isSliceOfLine := len(text) == rawLength
	if ok && !isSliceOfLine {
		*decodeBuf = text
	}
	return text, next, ok
}

type ndjsonChunk struct {
	keys []string
	cols []colBuf
	rows int
	ok   bool
}

func parseNDJSONChunk(chunk []byte, textKeys map[string]bool) ndjsonChunk {
	estRows := estimateChunkRows(chunk)
	var keys []string
	var keyBytes [][]byte
	keyIdx := make(map[string]int, 16)
	var cols []colBuf
	var keyBuf []byte
	var valBuf []byte
	rowCount := 0
	bad := ndjsonChunk{}
	var mixed []int

	rem := chunk
	for len(rem) > 0 {
		var line []byte
		line, rem = nextLine(rem)
		for len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			line = line[1:]
		}
		for len(line) > 0 && (line[len(line)-1] == '\r' || line[len(line)-1] == ' ' || line[len(line)-1] == '\t') {
			line = line[:len(line)-1]
		}
		if len(line) == 0 {
			continue
		}
		n := len(line)
		if line[0] != '{' || line[n-1] != '}' {
			return bad
		}

		i := 1
		fieldIdx := 0
		needComma, closed := false, false
		for i < n {
			for i < n && (line[i] == ' ' || line[i] == '\t') {
				i++
			}
			if i >= n {
				return bad
			}
			if line[i] == '}' {
				i++
				for i < n && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r') {
					i++
				}
				if i != n {
					return bad
				}
				closed = true
				break
			}
			if needComma {
				if line[i] != ',' {
					return bad
				}
				i++
				for i < n && (line[i] == ' ' || line[i] == '\t') {
					i++
				}
			}
			if i >= n || line[i] != '"' {
				return bad
			}

			kb, nextI, ok := scanJSONStringReusing(line, i, &keyBuf)
			if !ok {
				return bad
			}
			i = nextI

			for i < n && (line[i] == ' ' || line[i] == '\t') {
				i++
			}
			if i >= n || line[i] != ':' {
				return bad
			}
			i++
			for i < n && (line[i] == ' ' || line[i] == '\t') {
				i++
			}
			if i >= n {
				return bad
			}

			var ci int
			var exists bool
			if fieldIdx < len(keyBytes) && bytes.Equal(kb, keyBytes[fieldIdx]) {
				ci, exists = fieldIdx, true
			} else {
				ci, exists = keyIdx[string(kb)]
			}
			fieldIdx++
			if !exists {
				name := string(kb)
				ci = len(keys)
				keyIdx[name] = ci
				keys = append(keys, name)
				keyBytes = append(keyBytes, []byte(name))
				var cb colBuf
				for r := 0; r < rowCount; r++ {
					cb.pushNull()
				}
				if textKeys[name] {
					cb.initTypeCap(table.ColStr, estRows)
				}
				cols = append(cols, cb)
			}
			cb := &cols[ci]
			if cb.rows == rowCount+1 {
				cb.popLast()
			}

			var fits bool
			switch line[i] {
			case '"':
				vb, nI, ok := scanJSONStringReusing(line, i, &valBuf)
				if !ok {
					return bad
				}
				i = nI
				fits = cb.pushValCap(njvStr, false, 0, 0, vb, estRows)
			case 't':
				if i+4 > n || line[i+1] != 'r' || line[i+2] != 'u' || line[i+3] != 'e' {
					return bad
				}
				fits = cb.pushValCap(njvBool, true, 0, 0, line[i:i+4], estRows)
				i += 4
			case 'f':
				if i+5 > n || line[i+1] != 'a' || line[i+2] != 'l' || line[i+3] != 's' || line[i+4] != 'e' {
					return bad
				}
				fits = cb.pushValCap(njvBool, false, 0, 0, line[i:i+5], estRows)
				i += 5
			case 'n':
				if i+4 > n || line[i+1] != 'u' || line[i+2] != 'l' || line[i+3] != 'l' {
					return bad
				}
				i += 4
				fits = cb.pushValCap(njvNull, false, 0, 0, nil, estRows)
			case '{', '[':
				end, ok := SkipJSONNested(line, i)
				if !ok {
					return bad
				}
				fits = cb.pushValCap(njvStr, false, 0, 0, line[i:end], estRows)
				i = end
			default:
				vStart := i
				isFloat := false
				for i < n {
					c := line[i]
					if c == ',' || c == '}' || c == ' ' || c == '\t' {
						break
					}
					if c == '.' || c == 'e' || c == 'E' {
						isFloat = true
					}
					i++
				}
				if i == vStart {
					return bad
				}
				numBytes := line[vStart:i]
				iv, isInt := int64(0), false
				if !isFloat {
					iv, isInt = ParseInt64(numBytes)
				}
				if isInt {
					fits = cb.pushValCap(njvI64, false, iv, 0, numBytes, estRows)
				} else if fv, ok := ParseFloat64(numBytes); ok {
					fits = cb.pushValCap(njvF64, false, 0, fv, numBytes, estRows)
				} else if !isFloat && exceedsInt64(string(numBytes)) {
					fits = cb.pushValCap(njvStr, false, 0, 0, numBytes, estRows)
				} else {
					return bad
				}
			}
			if !fits {
				mixed = append(mixed, ci)
			}
			needComma = true
		}
		if !closed {
			return bad
		}

		rowCount++
		for ci := range cols {
			if cols[ci].rows < rowCount {
				cols[ci].pushNull()
			}
		}
	}

	if len(mixed) > 0 {
		if textKeys == nil {
			textKeys = make(map[string]bool)
		}
		for _, ci := range mixed {
			textKeys[keys[ci]] = true
		}
		return parseNDJSONChunk(chunk, textKeys)
	}
	return ndjsonChunk{keys: keys, cols: cols, rows: rowCount, ok: true}
}

func parseNDJSONFast(data []byte) (*table.Table, bool) {
	workers := 1
	if len(data) >= ParallelCSVThreshold {
		workers = runtime.NumCPU()
	}
	spans := SplitNewlineChunks(data, 0, workers)
	if len(spans) == 0 {
		return table.New(), true
	}

	results := make([]ndjsonChunk, len(spans))
	if len(spans) == 1 {
		results[0] = parseNDJSONChunk(data[spans[0].Start:spans[0].End], nil)
	} else {
		var wg sync.WaitGroup
		wg.Add(len(spans))
		for wi, span := range spans {
			go func(w int, chunk []byte) {
				defer wg.Done()
				results[w] = parseNDJSONChunk(chunk, nil)
			}(wi, data[span.Start:span.End])
		}
		wg.Wait()
	}

	totalRows := 0
	var header []string
	headerIdx := make(map[string]int)
	for _, res := range results {
		if !res.ok {
			return nil, false
		}
		totalRows += res.rows
		for _, k := range res.keys {
			if _, exists := headerIdx[k]; !exists {
				headerIdx[k] = len(header)
				header = append(header, k)
			}
		}
	}
	if totalRows == 0 || len(header) == 0 {
		return table.New(), true
	}

	chunks := make([]colChunk, len(results))
	for w := range results {
		chunks[w] = colChunk{rows: results[w].rows, cols: make([]*colBuf, len(header))}
		for ci, k := range results[w].keys {
			chunks[w].cols[headerIdx[k]] = &results[w].cols[ci]
		}
	}
	return mergeColChunks(header, chunks, func(w, ci int) {
		again := parseNDJSONChunk(data[spans[w].Start:spans[w].End], map[string]bool{header[ci]: true})
		for i, k := range again.keys {
			if k == header[ci] {
				*chunks[w].cols[ci] = again.cols[i]
			}
		}
	}), true
}

func parseObjectLines(data []byte, order *columnOrder) ([]map[string]interface{}, error) {
	var rows []map[string]interface{}
	rem := data
	for len(rem) > 0 {
		var line []byte
		line, rem = nextLine(rem)
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		obj, err := unmarshalObject(line)
		if err != nil {
			return nil, err
		}
		rows = append(rows, obj)
		order.addObject(line)
	}
	return rows, nil
}
