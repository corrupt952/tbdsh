package engine

import (
	"strconv"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

type cellClass uint8

const (
	cellNull cellClass = iota
	cellText
	cellStr
	cellBool
	cellInt
	cellFloat
)

type classSet uint8

const (
	sawColumn classSet = 1 << iota
	sawStr
	sawBool
	sawInt
	sawFloat
	sawNegativeZero

	sawValue = sawStr | sawBool | sawInt | sawFloat
)

var classBits = [...]classSet{cellNull: 0, cellText: 0, cellStr: sawStr, cellBool: sawBool, cellInt: sawInt, cellFloat: sawFloat}

func (s classSet) colType() table.ColType {
	switch values := s & sawValue; {
	case values == sawBool:
		return table.ColBool
	case values == 0 || values&(sawStr|sawBool) != 0:
		return table.ColStr
	case values&sawFloat != 0:
		return table.ColF64
	}
	return table.ColI64
}

func classifyText(text []byte) classSet {
	if formats.EqualFoldBool(text, true) || formats.EqualFoldBool(text, false) {
		return sawBool
	}
	if _, ok := formats.ParseInt64(text); ok {
		return sawInt
	}
	if _, ok := formats.ParseFloat64(text); ok {
		return sawFloat
	}
	return sawStr
}

type fusedCell struct {
	class   cellClass
	filled  bool
	b       bool
	i64     int64
	f64     float64
	raw     []byte
	scratch []byte
}

func (c *fusedCell) setText(text []byte) {
	c.raw = text
	if len(text) == 0 {
		c.class = cellNull
	} else {
		c.class = cellText
	}
}

func (c *fusedCell) convert(typ table.ColType) bool {
	switch typ {
	case table.ColI64:
		if c.class == cellText {
			var ok bool
			c.i64, ok = formats.ParseInt64(c.raw)
			return ok
		}
		return c.class == cellInt
	case table.ColF64:
		if c.class == cellText {
			var ok bool
			c.f64, ok = formats.ParseFloat64(c.raw)
			return ok
		}
		if c.class == cellInt {
			c.f64 = float64(c.i64)
			return true
		}
		return c.class == cellFloat
	case table.ColBool:
		if c.class == cellText {
			c.b = formats.EqualFoldBool(c.raw, true)
			return c.b || formats.EqualFoldBool(c.raw, false)
		}
		return c.class == cellBool
	}
	switch c.class {
	case cellBool:
		c.raw = c.formatted(table.ColBool)
	case cellInt:
		c.raw = c.formatted(table.ColI64)
	case cellFloat:
		c.raw = c.formatted(table.ColF64)
	}
	return true
}

func (c *fusedCell) formatted(typ table.ColType) []byte {
	switch typ {
	case table.ColBool:
		c.scratch = strconv.AppendBool(c.scratch[:0], c.b)
	case table.ColI64:
		c.scratch = strconv.AppendInt(c.scratch[:0], c.i64, 10)
	case table.ColF64:
		c.scratch = strconv.AppendFloat(c.scratch[:0], c.f64, 'g', -1, 64)
	}
	return c.scratch
}

func (c *fusedCell) appendKey(key []byte, typ table.ColType) []byte {
	if c.class == cellNull {
		return appendNullKey(key)
	}
	switch typ {
	case table.ColI64:
		return appendIntKey(key, c.i64)
	case table.ColF64:
		return appendFloatKey(key, c.f64)
	case table.ColBool:
		return appendBoolKey(key, c.b)
	}
	return appendTextKey(key, c.raw)
}

func (c *fusedCell) push(dst *table.Column) {
	if c.class == cellNull {
		dst.PushNull()
		return
	}
	switch dst.Type {
	case table.ColI64:
		dst.PushI64(c.i64)
	case table.ColF64:
		dst.PushF64(c.f64)
	case table.ColBool:
		dst.PushBool(c.b)
	default:
		dst.StrData = append(dst.StrData, c.raw...)
		dst.StrOff = append(dst.StrOff, uint32(len(dst.StrData)))
	}
}

type fusedRow struct {
	cells  []fusedCell
	filled []int
}

func newFusedRow(columns int) *fusedRow {
	return &fusedRow{cells: make([]fusedCell, columns), filled: make([]int, 0, columns)}
}

func (r *fusedRow) cell(slot int) (c *fusedCell, repeated bool) {
	for slot >= len(r.cells) {
		r.cells = append(r.cells, fusedCell{})
	}
	c = &r.cells[slot]
	if c.filled {
		return c, true
	}
	c.filled = true
	r.filled = append(r.filled, slot)
	return c, false
}

func (r *fusedRow) reset() {
	for _, slot := range r.filled {
		r.cells[slot].class = cellNull
		r.cells[slot].filled = false
	}
	r.filled = r.filled[:0]
}
