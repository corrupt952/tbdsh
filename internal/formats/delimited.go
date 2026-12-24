package formats

import (
	"bytes"
	"encoding/csv"
	"io"
	"runtime"
	"sync"

	"github.com/corrupt952/tbdsh/internal/table"
)

func ParseDelimited(r io.Reader, comma rune) (*table.Table, error) {
	data, err := ReadAllPrealloc(r)
	if err != nil {
		return nil, err
	}
	data = trimBOM(data)
	if comma < 128 {
		if len(bytes.TrimSpace(data)) == 0 {
			return table.New(), nil
		}
		if bytes.IndexByte(data, '"') < 0 {
			return parseUnquotedDelimited(data, byte(comma)), nil
		}
	}

	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = comma
	cr.FieldsPerRecord = -1

	records, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return table.New(), nil
	}
	header := records[0]
	dataRows := records[1:]

	colRaw := make([][]string, len(header))
	for ci := range header {
		colRaw[ci] = make([]string, len(dataRows))
		for ri := range dataRows {
			if ci < len(dataRows[ri]) {
				colRaw[ci][ri] = dataRows[ri][ci]
			}
		}
	}
	return BuildTableFromColumns(header, colRaw), nil
}

const ParallelCSVThreshold = 64 * 1024
const csvInferSampleRows = 256

type delimitedSample struct {
	types       []table.ColType
	decided     []bool
	avgStrBytes []int
	rowBytes    int
}

func sampleDelimited(body []byte, comma byte, nCols int) delimitedSample {
	guesses := make([]typeGuess, nCols)
	colBytes := make([]int, nCols)

	rem := body
	sampled := 0
	totalSampleBytes := 0
	for len(rem) > 0 && sampled < csvInferSampleRows {
		before := len(rem)
		var line []byte
		line, rem = nextLine(rem)
		if len(line) == 0 {
			continue
		}
		sampled++
		totalSampleBytes += before - len(rem)

		ci := 0
		fStart := 0
		nLine := len(line)
		for i := 0; i <= nLine && ci < nCols; i++ {
			if i == nLine || line[i] == comma {
				if i > fStart {
					f := line[fStart:i]
					colBytes[ci] += len(f)
					guesses[ci].addText(f)
				}
				ci++
				fStart = i + 1
			}
		}
	}

	s := delimitedSample{
		types:       make([]table.ColType, nCols),
		decided:     make([]bool, nCols),
		avgStrBytes: make([]int, nCols),
		rowBytes:    64,
	}
	for ci := range guesses {
		if sampled > 0 && colBytes[ci] > 0 {
			s.avgStrBytes[ci] = colBytes[ci]/sampled + 1
		} else {
			s.avgStrBytes[ci] = 8
		}
		s.types[ci] = guesses[ci].colType()
		s.decided[ci] = guesses[ci].seen
	}
	if sampled > 0 && totalSampleBytes > 0 {
		s.rowBytes = totalSampleBytes / sampled
		if s.rowBytes < 8 {
			s.rowBytes = 8
		}
	}
	return s
}

func rescanColumnAsStr(chunk []byte, comma byte, targetCol int, estRows int) colBuf {
	cb := newColBuf(table.ColStr, estRows, estRows*8)
	rem := chunk
	for len(rem) > 0 {
		var line []byte
		line, rem = nextLine(rem)
		if len(line) == 0 {
			continue
		}
		ci := 0
		fStart := 0
		nLine := len(line)
		found := false
		for i := 0; i <= nLine; i++ {
			if i == nLine || line[i] == comma {
				if ci == targetCol {
					if i > fStart {
						cb.strData = append(cb.strData, line[fStart:i]...)
						cb.strOff = append(cb.strOff, uint32(len(cb.strData)))
						cb.rows++
					} else {
						cb.pushNull()
					}
					found = true
					break
				}
				ci++
				fStart = i + 1
			}
		}
		if !found {
			cb.pushNull()
		}
	}
	return cb
}

func (cb *colBuf) pushCSVField(field []byte) bool {
	if len(field) == 0 {
		cb.pushNull()
		return true
	}
	if !cb.decided {
		cb.decide(field)
	}
	switch cb.typ {
	case table.ColStr:
		cb.strData = append(cb.strData, field...)
		cb.strOff = append(cb.strOff, uint32(len(cb.strData)))
	case table.ColI64:
		if v, ok := ParseInt64(field); ok {
			cb.i64 = append(cb.i64, v)
		} else if fv, ok := ParseFloat64(field); ok {
			cb.promoteI64ToF64()
			cb.f64 = append(cb.f64, fv)
		} else {
			return false
		}
	case table.ColF64:
		fv, ok := ParseFloat64(field)
		if !ok {
			return false
		}
		cb.f64 = append(cb.f64, fv)
	case table.ColBool:
		isTrue := EqualFoldBool(field, true)
		if !isTrue && !EqualFoldBool(field, false) {
			return false
		}
		cb.b = append(cb.b, isTrue)
	}
	cb.rows++
	return true
}

func (cb *colBuf) decide(first []byte) {
	var g typeGuess
	g.addText(first)
	cb.initType(g.colType())
}

func parseDelimitedChunk(chunk []byte, comma byte, sample delimitedSample) colChunk {
	nCols := len(sample.types)
	estRows := len(chunk)/sample.rowBytes + len(chunk)/(sample.rowBytes*16) + 16
	cols := make([]colBuf, nCols)
	for ci := range cols {
		strCap := estRows * sample.avgStrBytes[ci]
		if strCap < 64 {
			strCap = 64
		}
		cols[ci] = newColBuf(sample.types[ci], estRows, strCap)
		cols[ci].decided = sample.decided[ci]
	}
	needsStr := make([]bool, nCols)
	rowCount := 0

	n := len(chunk)
	pos := 0
	for pos < n {
		ch := chunk[pos]
		if ch == '\n' {
			pos++
			continue
		}
		if ch == '\r' {
			if pos+1 < n && chunk[pos+1] == '\n' {
				pos += 2
			} else {
				pos++
			}
			continue
		}

		ci := 0
		fStart := pos
		for {
			i := fStart
			for i < n {
				b := chunk[i]
				if b == comma || b == '\n' {
					break
				}
				i++
			}
			endOfLine := i == n || chunk[i] == '\n'
			fEnd := i
			if endOfLine && fEnd > fStart && chunk[fEnd-1] == '\r' {
				fEnd--
			}

			if ci < nCols && !needsStr[ci] {
				needsStr[ci] = !cols[ci].pushCSVField(chunk[fStart:fEnd])
			}

			ci++
			if endOfLine {
				if i < n {
					pos = i + 1
				} else {
					pos = n
				}
				break
			}
			fStart = i + 1
		}
		for ; ci < nCols; ci++ {
			if !needsStr[ci] {
				cols[ci].pushNull()
			}
		}
		rowCount++
	}

	out := colChunk{rows: rowCount, cols: make([]*colBuf, nCols)}
	for ci := range cols {
		if needsStr[ci] {
			cols[ci] = rescanColumnAsStr(chunk, comma, ci, rowCount)
		}
		out.cols[ci] = &cols[ci]
	}
	return out
}

func parseUnquotedDelimited(data []byte, comma byte) *table.Table {
	header, bodyStart, ok := ParseDelimitedHeader(data, comma)
	if !ok {
		return table.New()
	}
	body := data[bodyStart:]
	if len(bytes.TrimSpace(body)) == 0 {
		return emptyStrTable(header)
	}

	sample := sampleDelimited(body, comma, len(header))

	workers := 1
	if len(body) >= ParallelCSVThreshold {
		workers = runtime.NumCPU()
	}
	spans := SplitNewlineChunks(data, bodyStart, workers)
	if len(spans) == 0 {
		return emptyStrTable(header)
	}

	chunks := make([]colChunk, len(spans))
	if len(spans) == 1 {
		chunks[0] = parseDelimitedChunk(data[spans[0].Start:spans[0].End], comma, sample)
	} else {
		var wg sync.WaitGroup
		wg.Add(len(spans))
		for wi, span := range spans {
			go func(w int, chunk []byte) {
				defer wg.Done()
				chunks[w] = parseDelimitedChunk(chunk, comma, sample)
			}(wi, data[span.Start:span.End])
		}
		wg.Wait()
	}

	totalRows := 0
	for _, ch := range chunks {
		totalRows += ch.rows
	}
	if totalRows == 0 {
		return emptyStrTable(header)
	}

	return mergeColChunks(header, chunks, func(w, ci int) {
		cb := chunks[w].cols[ci]
		if cb.rows > 0 {
			*cb = rescanColumnAsStr(data[spans[w].Start:spans[w].End], comma, ci, cb.rows)
		}
	})
}
