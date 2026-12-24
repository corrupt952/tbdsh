package formats

import (
	"bytes"
	"runtime"
	"sync"

	"github.com/corrupt952/tbdsh/internal/table"
)

type ltsvChunk struct {
	keys []string
	cols []colBuf
	rows int
}

type ltsvPair struct {
	label []byte
	val   []byte
}

func ParseLTSVTable(data []byte) (*table.Table, error) {
	body := trimBOM(data)
	if len(body) == 0 {
		return table.New(), nil
	}

	workers := 1
	if len(body) >= ParallelCSVThreshold {
		workers = runtime.NumCPU()
	}
	spans := SplitNewlineChunks(body, 0, workers)
	if len(spans) == 0 {
		return table.New(), nil
	}

	results := make([]ltsvChunk, len(spans))
	if len(spans) == 1 {
		results[0] = parseLTSVChunk(body[spans[0].Start:spans[0].End])
	} else {
		var wg sync.WaitGroup
		wg.Add(len(spans))
		for wi, span := range spans {
			go func(w int, chunk []byte) {
				defer wg.Done()
				results[w] = parseLTSVChunk(chunk)
			}(wi, body[span.Start:span.End])
		}
		wg.Wait()
	}

	totalRows := 0
	var header []string
	headerIdx := make(map[string]int)
	for _, res := range results {
		totalRows += res.rows
		for _, k := range res.keys {
			if _, exists := headerIdx[k]; !exists {
				headerIdx[k] = len(header)
				header = append(header, k)
			}
		}
	}
	if totalRows == 0 || len(header) == 0 {
		return table.New(), nil
	}

	chunks := make([]colChunk, len(results))
	for w := range results {
		chunks[w] = colChunk{rows: results[w].rows, cols: make([]*colBuf, len(header))}
		for ci, k := range results[w].keys {
			chunks[w].cols[headerIdx[k]] = &results[w].cols[ci]
		}
	}
	return mergeColChunks(header, chunks, func(w, ci int) {
		cb := chunks[w].cols[ci]
		if cb != nil && cb.rows > 0 {
			*cb = rescanLTSVColumnAsStr(body[spans[w].Start:spans[w].End], []byte(header[ci]), cb.rows)
		}
	}), nil
}

func estimateChunkRows(chunk []byte) int {
	nl := bytes.IndexByte(chunk, '\n')
	lineLen := nl + 1
	if lineLen < 16 {
		lineLen = 64
	}
	est := len(chunk)/lineLen + len(chunk)/(lineLen*16) + 16
	if est < 16 {
		est = 16
	}
	return est
}

func parseLTSVChunk(chunk []byte) ltsvChunk {
	estRows := estimateChunkRows(chunk)
	var keys []string
	var keyBytes [][]byte
	keyIdx := make(map[string]int, 16)
	var cols []colBuf
	var needsStr []bool
	var pairs []ltsvPair
	var rowVals [][]byte
	var rowSeen []int
	rowCount := 0

	rem := chunk
	for len(rem) > 0 {
		var line []byte
		line, rem = nextLine(rem)
		if len(line) == 0 {
			continue
		}

		pairs = pairs[:0]
		hasNonEmpty := false
		frem := line
		for {
			tab := bytes.IndexByte(frem, '\t')
			var field []byte
			var more bool
			if tab < 0 {
				field = frem
			} else {
				field = frem[:tab]
				frem = frem[tab+1:]
				more = true
			}
			colon := bytes.IndexByte(field, ':')
			if colon > 0 {
				val := field[colon+1:]
				if len(val) > 0 {
					hasNonEmpty = true
				}
				pairs = append(pairs, ltsvPair{label: field[:colon], val: val})
			}
			if !more {
				break
			}
		}
		if !hasNonEmpty {
			continue
		}

		rowID := rowCount + 1
		if len(pairs) == len(keys) {
			fast := true
			for fi, p := range pairs {
				if !bytes.Equal(p.label, keyBytes[fi]) {
					fast = false
					break
				}
			}
			if fast {
				for ci, p := range pairs {
					if !needsStr[ci] {
						if !cols[ci].pushLTSVField(p.val, estRows) {
							needsStr[ci] = true
						}
					}
				}
				rowCount = rowID
				continue
			}
		}

		for fi, p := range pairs {
			var ci int
			var ok bool
			if fi < len(keyBytes) && bytes.Equal(p.label, keyBytes[fi]) {
				ci, ok = fi, true
			} else {
				ci, ok = keyIdx[string(p.label)]
			}
			if !ok {
				name := string(p.label)
				ci = len(keys)
				keyIdx[name] = ci
				keys = append(keys, name)
				keyBytes = append(keyBytes, []byte(name))
				var cb colBuf
				for r := 0; r < rowCount; r++ {
					cb.pushNull()
				}
				cols = append(cols, cb)
				needsStr = append(needsStr, false)
				rowVals = append(rowVals, nil)
				rowSeen = append(rowSeen, 0)
			}
			rowVals[ci] = p.val
			rowSeen[ci] = rowID
		}

		for ci := range cols {
			if needsStr[ci] {
				continue
			}
			if rowSeen[ci] == rowID {
				if !cols[ci].pushLTSVField(rowVals[ci], estRows) {
					needsStr[ci] = true
				}
			} else {
				cols[ci].pushNull()
			}
		}
		rowCount = rowID
	}

	for ci := range cols {
		if needsStr[ci] {
			cols[ci] = rescanLTSVColumnAsStr(chunk, keyBytes[ci], rowCount)
		}
	}
	return ltsvChunk{keys: keys, cols: cols, rows: rowCount}
}

func (cb *colBuf) pushLTSVField(field []byte, estRows int) bool {
	if len(field) == 0 {
		cb.pushNull()
		return true
	}
	if !cb.decided {
		var g typeGuess
		g.addText(field)
		cb.initTypeCap(g.colType(), estRows)
	}
	row := cb.rows
	ok := cb.pushCSVField(field)
	if ok && cb.typ == table.ColI64 && cb.i64[row] == 0 && field[0] == '-' {
		cb.negZeroRows = append(cb.negZeroRows, row)
	}
	return ok
}

func (cb *colBuf) initTypeCap(typ table.ColType, estRows int) {
	cb.typ = typ
	cb.decided = true
	n := cb.rows
	capRows := estRows
	if capRows < n+64 {
		capRows = n + 64
	}
	cb.strData, cb.strOff = nil, nil
	switch typ {
	case table.ColI64:
		cb.i64 = make([]int64, n, capRows)
	case table.ColF64:
		cb.f64 = make([]float64, n, capRows)
	case table.ColBool:
		cb.b = make([]bool, n, capRows)
	case table.ColStr:
		cb.strOff = make([]uint32, n+1, capRows+1)
		cb.strData = make([]byte, 0, capRows*12)
	}
}

func rescanLTSVColumnAsStr(chunk []byte, target []byte, estRows int) colBuf {
	cb := newColBuf(table.ColStr, estRows, estRows*12)
	rem := chunk
	for len(rem) > 0 {
		var line []byte
		line, rem = nextLine(rem)
		if len(line) == 0 {
			continue
		}
		hasNonEmpty := false
		var matched []byte
		frem := line
		for {
			tab := bytes.IndexByte(frem, '\t')
			var field []byte
			var more bool
			if tab < 0 {
				field = frem
			} else {
				field = frem[:tab]
				frem = frem[tab+1:]
				more = true
			}
			colon := bytes.IndexByte(field, ':')
			if colon > 0 {
				val := field[colon+1:]
				if len(val) > 0 {
					hasNonEmpty = true
				}
				if bytes.Equal(field[:colon], target) {
					matched = val
				}
			}
			if !more {
				break
			}
		}
		if !hasNonEmpty {
			continue
		}
		if len(matched) == 0 {
			cb.pushNull()
		} else {
			cb.strData = append(cb.strData, matched...)
			cb.strOff = append(cb.strOff, uint32(len(cb.strData)))
			cb.rows++
		}
	}
	return cb
}
