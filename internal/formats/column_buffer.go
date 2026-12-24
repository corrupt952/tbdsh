package formats

import (
	"math"
	"sync"

	"github.com/corrupt952/tbdsh/internal/table"
)

type colBuf struct {
	typ         table.ColType
	decided     bool
	hasNulls    bool
	nulls       []byte
	rows        int
	i64         []int64
	f64         []float64
	b           []bool
	strData     []byte
	strOff      []uint32
	negZeroRows []int
}

func newColBuf(typ table.ColType, capRows, strCap int) colBuf {
	cb := colBuf{typ: typ, decided: true}
	switch typ {
	case table.ColI64:
		cb.i64 = make([]int64, 0, capRows)
	case table.ColF64:
		cb.f64 = make([]float64, 0, capRows)
	case table.ColBool:
		cb.b = make([]bool, 0, capRows)
	case table.ColStr:
		cb.strOff = make([]uint32, 1, capRows+1)
		cb.strData = make([]byte, 0, strCap)
	}
	return cb
}

func (cb *colBuf) markNull(row int) {
	cb.hasNulls = true
	byteIdx := row >> 3
	if len(cb.nulls) <= byteIdx {
		newCap := len(cb.nulls) * 2
		if newCap <= byteIdx {
			newCap = byteIdx + 16
		}
		grown := make([]byte, newCap)
		copy(grown, cb.nulls)
		cb.nulls = grown
	}
	cb.nulls[byteIdx] |= 1 << (uint(row) & 7)
}

func (cb *colBuf) clearNull(row int) {
	byteIdx := row >> 3
	if byteIdx < len(cb.nulls) {
		cb.nulls[byteIdx] &^= 1 << (uint(row) & 7)
	}
}

func (cb *colBuf) isNull(row int) bool {
	byteIdx := row >> 3
	if byteIdx >= len(cb.nulls) {
		return false
	}
	return cb.nulls[byteIdx]&(1<<(uint(row)&7)) != 0
}

func (cb *colBuf) hasSlots() bool {
	return cb.decided || cb.typ == table.ColStr
}

func (cb *colBuf) pushNull() {
	if cb.hasSlots() {
		switch cb.typ {
		case table.ColI64:
			cb.i64 = append(cb.i64, 0)
		case table.ColF64:
			cb.f64 = append(cb.f64, 0)
		case table.ColBool:
			cb.b = append(cb.b, false)
		case table.ColStr:
			if len(cb.strOff) == 0 {
				cb.strOff = []uint32{0}
			}
			cb.strOff = append(cb.strOff, uint32(len(cb.strData)))
		}
	}
	cb.markNull(cb.rows)
	cb.rows++
}

func (cb *colBuf) popLast() {
	if cb.rows == 0 {
		return
	}
	cb.rows--
	cb.clearNull(cb.rows)
	if !cb.hasSlots() {
		return
	}
	switch cb.typ {
	case table.ColI64:
		cb.i64 = cb.i64[:cb.rows]
	case table.ColF64:
		cb.f64 = cb.f64[:cb.rows]
	case table.ColBool:
		cb.b = cb.b[:cb.rows]
	case table.ColStr:
		cb.strOff = cb.strOff[:cb.rows+1]
		cb.strData = cb.strData[:cb.strOff[cb.rows]]
	}
}

func (cb *colBuf) initType(typ table.ColType) {
	cb.typ = typ
	cb.decided = true
	n := cb.rows
	cb.strData, cb.strOff = nil, nil
	switch typ {
	case table.ColI64:
		cb.i64 = make([]int64, n, n+64)
	case table.ColF64:
		cb.f64 = make([]float64, n, n+64)
	case table.ColBool:
		cb.b = make([]bool, n, n+64)
	case table.ColStr:
		cb.strOff = make([]uint32, n+1, n+65)
		cb.strData = make([]byte, 0, (n+64)*8)
	}
}

func (cb *colBuf) promoteI64ToF64() {
	f64 := make([]float64, len(cb.i64), cap(cb.i64))
	for i, v := range cb.i64 {
		f64[i] = float64(v)
	}
	for _, r := range cb.negZeroRows {
		if r < len(f64) {
			f64[r] = math.Copysign(0, -1)
		}
	}
	cb.negZeroRows = nil
	cb.i64 = nil
	cb.f64 = f64
	cb.typ = table.ColF64
}

type colChunk struct {
	rows int
	cols []*colBuf
}

func unifiedColType(chunks []colChunk, ci int) table.ColType {
	hasStr, hasBool, hasI64, hasF64 := false, false, false, false
	for _, ch := range chunks {
		cb := ch.cols[ci]
		if cb == nil || !cb.decided {
			continue
		}
		switch cb.typ {
		case table.ColStr:
			hasStr = true
		case table.ColBool:
			hasBool = true
		case table.ColI64:
			hasI64 = true
		case table.ColF64:
			hasF64 = true
		}
	}
	switch {
	case hasStr || (hasBool && (hasI64 || hasF64)):
		return table.ColStr
	case hasBool:
		return table.ColBool
	case hasF64:
		return table.ColF64
	case hasI64:
		return table.ColI64
	}
	return table.ColStr
}

func mergeColChunks(header []string, chunks []colChunk, toStr func(chunk, col int)) *table.Table {
	totalRows := 0
	for _, ch := range chunks {
		totalRows += ch.rows
	}
	tbl := table.New()
	tbl.Cols = make([]table.Column, len(header))
	merge := func(ci int) {
		typ := unifiedColType(chunks, ci)
		for w, ch := range chunks {
			cb := ch.cols[ci]
			switch {
			case cb == nil:
			case !cb.hasSlots():
				cb.initType(typ)
			case cb.typ == typ:
			case typ == table.ColF64 && cb.typ == table.ColI64:
				cb.promoteI64ToF64()
			case typ == table.ColStr:
				toStr(w, ci)
			}
		}
		tbl.Cols[ci] = joinColBufs(header[ci], typ, chunks, ci, totalRows)
	}

	if len(chunks) > 1 && len(header) > 1 && totalRows >= 10000 {
		var wg sync.WaitGroup
		wg.Add(len(header))
		for ci := range header {
			go func(c int) {
				defer wg.Done()
				merge(c)
			}(ci)
		}
		wg.Wait()
		return tbl
	}
	for ci := range header {
		merge(ci)
	}
	return tbl
}

func joinColBufs(name string, typ table.ColType, chunks []colChunk, ci, totalRows int) table.Column {
	dst := table.Column{Name: name, Type: typ}

	if len(chunks) == 1 && chunks[0].cols[ci] != nil {
		cb := chunks[0].cols[ci]
		dst.I64 = cb.i64
		dst.F64 = cb.f64
		dst.Bool = cb.b
		dst.StrData = cb.strData
		dst.StrOff = cb.strOff
		if cb.hasNulls {
			need := (cb.rows + 7) >> 3
			if len(cb.nulls) < need {
				buf := make([]byte, need)
				copy(buf, cb.nulls)
				dst.Nulls = buf
			} else {
				dst.Nulls = cb.nulls[:need]
			}
		}
		return dst
	}

	anyNulls := false
	totalStrBytes := 0
	for _, ch := range chunks {
		cb := ch.cols[ci]
		if cb == nil {
			anyNulls = anyNulls || ch.rows > 0
			continue
		}
		anyNulls = anyNulls || cb.hasNulls
		if typ == table.ColStr {
			totalStrBytes += len(cb.strData)
		}
	}

	switch typ {
	case table.ColI64:
		dst.I64 = make([]int64, totalRows)
		pos := 0
		for _, ch := range chunks {
			if cb := ch.cols[ci]; cb != nil {
				copy(dst.I64[pos:], cb.i64)
			}
			pos += ch.rows
		}
	case table.ColF64:
		dst.F64 = make([]float64, totalRows)
		pos := 0
		for _, ch := range chunks {
			if cb := ch.cols[ci]; cb != nil {
				copy(dst.F64[pos:], cb.f64)
			}
			pos += ch.rows
		}
	case table.ColBool:
		dst.Bool = make([]bool, totalRows)
		pos := 0
		for _, ch := range chunks {
			if cb := ch.cols[ci]; cb != nil {
				copy(dst.Bool[pos:], cb.b)
			}
			pos += ch.rows
		}
	case table.ColStr:
		dst.StrData = make([]byte, totalStrBytes)
		dst.StrOff = make([]uint32, totalRows+1)
		dataPos := 0
		offPos := 1
		for _, ch := range chunks {
			cb := ch.cols[ci]
			if cb == nil {
				for r := 0; r < ch.rows; r++ {
					dst.StrOff[offPos] = uint32(dataPos)
					offPos++
				}
				continue
			}
			baseOff := uint32(dataPos)
			dataPos += copy(dst.StrData[dataPos:], cb.strData)
			if nOff := len(cb.strOff) - 1; nOff > 0 {
				dstSlice := dst.StrOff[offPos : offPos+nOff]
				for r, off := range cb.strOff[1 : 1+nOff] {
					dstSlice[r] = baseOff + off
				}
				offPos += nOff
			}
		}
	}

	if anyNulls {
		dst.Nulls = make([]byte, (totalRows+7)>>3)
		base := 0
		for _, ch := range chunks {
			cb := ch.cols[ci]
			for r := 0; r < ch.rows; r++ {
				if cb == nil || (cb.hasNulls && cb.isNull(r)) {
					idx := base + r
					dst.Nulls[idx>>3] |= 1 << (uint(idx) & 7)
				}
			}
			base += ch.rows
		}
	}
	return dst
}
