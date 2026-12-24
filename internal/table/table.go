package table

import "fmt"

type ColType uint8

const (
	ColI64 ColType = iota
	ColF64
	ColStr
	ColBool
)

var colTypeNames = [...]string{ColI64: "i64", ColF64: "f64", ColStr: "str", ColBool: "bool"}

func (t ColType) valid() bool { return int(t) < len(colTypeNames) }

func (t ColType) String() string {
	if !t.valid() {
		return fmt.Sprintf("ColType(%d)", t)
	}
	return colTypeNames[t]
}

type Column struct {
	Name    string
	Type    ColType
	Unit    DisplayUnit
	I64     []int64
	F64     []float64
	Bool    []bool
	StrData []byte
	StrOff  []uint32
	Nulls   []byte
}

type Table struct {
	Cols []Column
}

func New() *Table {
	return &Table{}
}

func newColumn(name string, typ ColType, unit DisplayUnit) Column {
	col := Column{Name: name, Type: typ, Unit: unit}
	if typ == ColStr {
		col.ensureStrOff()
	}
	return col
}

func (t *Table) AddCol(name string, typ ColType) *Column {
	return t.AddColWithUnit(name, typ, UnitNone)
}

func (t *Table) AddColWithUnit(name string, typ ColType, unit DisplayUnit) *Column {
	t.Cols = append(t.Cols, newColumn(name, typ, unit))
	return &t.Cols[len(t.Cols)-1]
}

func (t *Table) FindCol(name string) int {
	for i := range t.Cols {
		if t.Cols[i].Name == name {
			return i
		}
	}
	return -1
}

func (t *Table) CloneSchema() *Table {
	out := &Table{Cols: make([]Column, len(t.Cols))}
	for i := range t.Cols {
		c := &t.Cols[i]
		out.Cols[i] = newColumn(c.Name, c.Type, c.Unit)
	}
	return out
}

func (t *Table) RowCount() int {
	if len(t.Cols) == 0 {
		return 0
	}
	return t.Cols[0].Len()
}

func (t *Table) SizeBytes() int64 {
	var size int64
	for i := range t.Cols {
		c := &t.Cols[i]
		size += int64(8*len(c.I64) + 8*len(c.F64) + len(c.Bool) + len(c.StrData) + 4*len(c.StrOff) + len(c.Nulls))
	}
	return size
}

func (t *Table) RowAt(row int) []any {
	out := make([]any, len(t.Cols))
	for i := range t.Cols {
		c := &t.Cols[i]
		if c.IsNull(row) {
			continue
		}
		switch c.Type {
		case ColI64:
			out[i] = c.I64[row]
		case ColF64:
			out[i] = c.F64[row]
		case ColBool:
			out[i] = c.Bool[row]
		case ColStr:
			out[i] = c.StrAt(row)
		}
	}
	return out
}

func (c *Column) Len() int {
	switch c.Type {
	case ColI64:
		return len(c.I64)
	case ColF64:
		return len(c.F64)
	case ColBool:
		return len(c.Bool)
	case ColStr:
		if len(c.StrOff) == 0 {
			return 0
		}
		return len(c.StrOff) - 1
	default:
		return 0
	}
}

func (c *Column) markNull(row int) {
	byteIdx := row >> 3
	if len(c.Nulls) <= byteIdx {
		newLen := len(c.Nulls) * 2
		if newLen < byteIdx+1 {
			newLen = byteIdx + 16
		}
		grown := make([]byte, newLen)
		copy(grown, c.Nulls)
		c.Nulls = grown
	}
	c.Nulls[byteIdx] |= 1 << (uint(row) & 7)
}

func (c *Column) ensureStrOff() {
	if len(c.StrOff) == 0 {
		c.StrOff = []uint32{0}
	}
}

func (c *Column) PushI64(v int64) {
	c.I64 = append(c.I64, v)
}

func (c *Column) PushF64(v float64) {
	c.F64 = append(c.F64, v)
}

func (c *Column) PushBool(v bool) {
	c.Bool = append(c.Bool, v)
}

func (c *Column) PushString(s string) {
	c.ensureStrOff()
	c.StrData = append(c.StrData, s...)
	c.StrOff = append(c.StrOff, uint32(len(c.StrData)))
}

func (c *Column) PushNull() {
	row := c.Len()
	switch c.Type {
	case ColI64:
		c.PushI64(0)
	case ColF64:
		c.PushF64(0)
	case ColBool:
		c.PushBool(false)
	case ColStr:
		c.PushString("")
	}
	c.markNull(row)
}

func (c *Column) IsNull(row int) bool {
	byteIdx := row >> 3
	if byteIdx >= len(c.Nulls) {
		return false
	}
	return c.Nulls[byteIdx]&(1<<(uint(row)&7)) != 0
}

func (c *Column) HasNulls() bool {
	for _, b := range c.Nulls {
		if b != 0 {
			return true
		}
	}
	return false
}

func (c *Column) StrAt(row int) string {
	return string(c.StrData[c.StrOff[row]:c.StrOff[row+1]])
}

func (t *Table) Slice(start, end int) *Table {
	if start < 0 {
		start = 0
	}
	n := t.RowCount()
	if end > n {
		end = n
	}
	if start >= end {
		return t.CloneSchema()
	}
	count := end - start
	out := t.CloneSchema()
	for ci := range t.Cols {
		src := &t.Cols[ci]
		dst := &out.Cols[ci]
		switch src.Type {
		case ColI64:
			dst.I64 = make([]int64, count)
			copy(dst.I64, src.I64[start:end])
		case ColF64:
			dst.F64 = make([]float64, count)
			copy(dst.F64, src.F64[start:end])
		case ColBool:
			dst.Bool = make([]bool, count)
			copy(dst.Bool, src.Bool[start:end])
		case ColStr:
			base := src.StrOff[start]
			top := src.StrOff[end]
			dst.StrData = make([]byte, top-base)
			copy(dst.StrData, src.StrData[base:top])
			dst.StrOff = make([]uint32, count+1)
			for i := 1; i <= count; i++ {
				dst.StrOff[i] = src.StrOff[start+i] - base
			}
		}
		if src.HasNulls() {
			for i := 0; i < count; i++ {
				if src.IsNull(start + i) {
					dst.markNull(i)
				}
			}
		}
	}
	return out
}

func (t *Table) Materialize(indices []int) *Table {
	out := t.CloneSchema()
	n := len(indices)
	for ci := range t.Cols {
		src := &t.Cols[ci]
		dst := &out.Cols[ci]
		hasNulls := src.HasNulls()
		switch src.Type {
		case ColI64:
			dst.I64 = make([]int64, n)
			if !hasNulls {
				for ri, row := range indices {
					dst.I64[ri] = src.I64[row]
				}
			} else {
				for ri, row := range indices {
					if src.IsNull(row) {
						dst.markNull(ri)
					} else {
						dst.I64[ri] = src.I64[row]
					}
				}
			}
		case ColF64:
			dst.F64 = make([]float64, n)
			if !hasNulls {
				for ri, row := range indices {
					dst.F64[ri] = src.F64[row]
				}
			} else {
				for ri, row := range indices {
					if src.IsNull(row) {
						dst.markNull(ri)
					} else {
						dst.F64[ri] = src.F64[row]
					}
				}
			}
		case ColBool:
			dst.Bool = make([]bool, n)
			if !hasNulls {
				for ri, row := range indices {
					dst.Bool[ri] = src.Bool[row]
				}
			} else {
				for ri, row := range indices {
					if src.IsNull(row) {
						dst.markNull(ri)
					} else {
						dst.Bool[ri] = src.Bool[row]
					}
				}
			}
		case ColStr:
			totalBytes := 0
			if !hasNulls {
				for _, row := range indices {
					totalBytes += int(src.StrOff[row+1] - src.StrOff[row])
				}
			} else {
				for _, row := range indices {
					if !src.IsNull(row) {
						totalBytes += int(src.StrOff[row+1] - src.StrOff[row])
					}
				}
			}
			dst.StrData = make([]byte, totalBytes)
			dst.StrOff = make([]uint32, n+1)
			pos := 0
			if !hasNulls {
				for ri, row := range indices {
					pos += copy(dst.StrData[pos:], src.StrData[src.StrOff[row]:src.StrOff[row+1]])
					dst.StrOff[ri+1] = uint32(pos)
				}
			} else {
				for ri, row := range indices {
					if src.IsNull(row) {
						dst.StrOff[ri+1] = uint32(pos)
						dst.markNull(ri)
					} else {
						pos += copy(dst.StrData[pos:], src.StrData[src.StrOff[row]:src.StrOff[row+1]])
						dst.StrOff[ri+1] = uint32(pos)
					}
				}
			}
		}
	}
	return out
}

func (t *Table) AppendTable(other *Table) error {
	if other == nil {
		return nil
	}
	if len(t.Cols) != len(other.Cols) {
		return fmt.Errorf("table append: column count mismatch (%d vs %d)", len(t.Cols), len(other.Cols))
	}
	for i := range t.Cols {
		if t.Cols[i].Type != other.Cols[i].Type {
			return fmt.Errorf("table append: column %d (%s) type mismatch (%s vs %s)",
				i, t.Cols[i].Name, t.Cols[i].Type, other.Cols[i].Type)
		}
	}
	otherRows := other.RowCount()
	if otherRows == 0 {
		return nil
	}
	for i := range t.Cols {
		dst := &t.Cols[i]
		src := &other.Cols[i]
		base := dst.Len()
		switch dst.Type {
		case ColI64:
			dst.I64 = append(dst.I64, src.I64...)
		case ColF64:
			dst.F64 = append(dst.F64, src.F64...)
		case ColBool:
			dst.Bool = append(dst.Bool, src.Bool...)
		case ColStr:
			dst.ensureStrOff()
			baseOff := uint32(len(dst.StrData))
			dst.StrData = append(dst.StrData, src.StrData...)
			for r := 1; r < len(src.StrOff); r++ {
				dst.StrOff = append(dst.StrOff, baseOff+src.StrOff[r])
			}
		}
		if src.HasNulls() {
			for r := 0; r < otherRows; r++ {
				if src.IsNull(r) {
					dst.markNull(base + r)
				}
			}
		}
	}
	return nil
}
