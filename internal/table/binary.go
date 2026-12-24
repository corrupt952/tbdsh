package table

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	binaryMagic   = "RLST"
	binaryVersion = uint8(1)
)

const minEncodedColumnSize = 2 + 1 + 1 + 1 + 4

var errTruncated = errors.New("table decode: unexpected EOF")

func (t *Table) EncodeBinary() []byte {
	le := binary.LittleEndian
	buf := append([]byte(binaryMagic), binaryVersion)
	buf = le.AppendUint32(buf, uint32(len(t.Cols)))
	buf = le.AppendUint32(buf, uint32(t.RowCount()))
	for i := range t.Cols {
		c := &t.Cols[i]
		buf = le.AppendUint16(buf, uint16(len(c.Name)))
		buf = append(buf, c.Name...)
		buf = append(buf, byte(c.Type), byte(c.Unit))
		buf = appendNulls(buf, c)
		buf = appendValues(buf, c)
	}
	return buf
}

func bitmapLen(rows int) int { return (rows + 7) >> 3 }

func usedBits(rows int) byte {
	if rows&7 == 0 {
		return 0xff
	}
	return 1<<(uint(rows)&7) - 1
}

func appendNulls(buf []byte, c *Column) []byte {
	if !c.HasNulls() {
		return append(buf, 0)
	}
	rows := c.Len()
	bitmap := make([]byte, bitmapLen(rows))
	copy(bitmap, c.Nulls)
	if len(bitmap) > 0 {
		bitmap[len(bitmap)-1] &= usedBits(rows)
	}
	buf = append(buf, 1)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(bitmap)))
	return append(buf, bitmap...)
}

func appendValues(buf []byte, c *Column) []byte {
	le := binary.LittleEndian
	switch c.Type {
	case ColI64:
		buf = le.AppendUint32(buf, uint32(len(c.I64)))
		for _, v := range c.I64 {
			buf = le.AppendUint64(buf, uint64(v))
		}
	case ColF64:
		buf = le.AppendUint32(buf, uint32(len(c.F64)))
		for _, v := range c.F64 {
			buf = le.AppendUint64(buf, math.Float64bits(v))
		}
	case ColBool:
		buf = le.AppendUint32(buf, uint32(len(c.Bool)))
		packed := make([]byte, bitmapLen(len(c.Bool)))
		for i, v := range c.Bool {
			if v {
				packed[i>>3] |= 1 << (uint(i) & 7)
			}
		}
		buf = append(buf, packed...)
	case ColStr:
		offs := c.StrOff
		if len(offs) == 0 {
			offs = []uint32{0}
		}
		buf = le.AppendUint32(buf, uint32(len(offs)))
		for _, off := range offs {
			buf = le.AppendUint32(buf, off)
		}
		data := c.StrData[:offs[len(offs)-1]]
		buf = le.AppendUint32(buf, uint32(len(data)))
		buf = append(buf, data...)
	}
	return buf
}

type binaryReader struct {
	rest []byte
	err  error
}

func (r *binaryReader) take(n uint64) []byte {
	if r.err != nil {
		return nil
	}
	if n > uint64(len(r.rest)) {
		r.err = errTruncated
		return nil
	}
	b := r.rest[:n]
	r.rest = r.rest[n:]
	return b
}

func (r *binaryReader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *binaryReader) u16() uint16 {
	if b := r.take(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *binaryReader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func DecodeBinary(data []byte) (*Table, error) {
	if len(data) < len(binaryMagic)+1+4+4 {
		return nil, errors.New("table decode: truncated header")
	}
	if string(data[:len(binaryMagic)]) != binaryMagic {
		return nil, errors.New("table decode: invalid magic")
	}
	r := &binaryReader{rest: data[len(binaryMagic):]}
	if v := r.u8(); v != binaryVersion {
		return nil, fmt.Errorf("table decode: unsupported version %d", v)
	}
	colCount := r.u32()
	rows := r.u32()
	if uint64(colCount) > uint64(len(r.rest)/minEncodedColumnSize) {
		return nil, fmt.Errorf("table decode: column count %d exceeds input size", colCount)
	}
	if colCount == 0 && rows != 0 {
		return nil, fmt.Errorf("table decode: %d rows without columns", rows)
	}

	tbl := &Table{Cols: make([]Column, int(colCount))}
	for i := range tbl.Cols {
		if err := r.column(&tbl.Cols[i], rows); err != nil {
			return nil, err
		}
	}
	if len(r.rest) != 0 {
		return nil, fmt.Errorf("table decode: %d trailing bytes", len(r.rest))
	}
	return tbl, nil
}

func (r *binaryReader) column(c *Column, rows uint32) error {
	c.Name = string(r.take(uint64(r.u16())))
	c.Type = ColType(r.u8())
	c.Unit = DisplayUnit(r.u8())
	hasNulls := r.u8()
	if r.err != nil {
		return r.err
	}
	if !c.Type.valid() {
		return fmt.Errorf("table decode: unknown column type %d", c.Type)
	}
	if !c.Unit.valid() {
		return fmt.Errorf("table decode: unknown display unit %d", c.Unit)
	}

	switch hasNulls {
	case 0:
	case 1:
		if err := r.nulls(c, rows); err != nil {
			return err
		}
	default:
		return fmt.Errorf("table decode: invalid null flag %d", hasNulls)
	}

	count := uint64(r.u32())
	want := uint64(rows)
	if c.Type == ColStr {
		want++
	}
	if r.err != nil {
		return r.err
	}
	if count != want {
		return fmt.Errorf("table decode: column %q has %d entries, want %d", c.Name, count, want)
	}

	switch c.Type {
	case ColI64:
		if b := r.take(count * 8); r.err == nil {
			c.I64 = make([]int64, count)
			for i := range c.I64 {
				c.I64[i] = int64(binary.LittleEndian.Uint64(b[i*8:]))
			}
		}
	case ColF64:
		if b := r.take(count * 8); r.err == nil {
			c.F64 = make([]float64, count)
			for i := range c.F64 {
				c.F64[i] = math.Float64frombits(binary.LittleEndian.Uint64(b[i*8:]))
			}
		}
	case ColBool:
		if b := r.take((count + 7) / 8); r.err == nil {
			c.Bool = make([]bool, count)
			for i := range c.Bool {
				c.Bool[i] = b[i>>3]&(1<<(uint(i)&7)) != 0
			}
		}
	case ColStr:
		return r.strings(c, count)
	}
	return r.err
}

func (r *binaryReader) nulls(c *Column, rows uint32) error {
	n := uint64(r.u32())
	if r.err != nil {
		return r.err
	}
	if want := (uint64(rows) + 7) / 8; n != want {
		return fmt.Errorf("table decode: null bitmap of column %q is %d bytes, want %d", c.Name, n, want)
	}
	b := r.take(n)
	if r.err != nil {
		return r.err
	}
	if len(b) > 0 && b[len(b)-1]&^usedBits(int(rows)) != 0 {
		return fmt.Errorf("table decode: null bitmap of column %q marks rows beyond %d", c.Name, rows)
	}
	c.Nulls = append([]byte{}, b...)
	return nil
}

func (r *binaryReader) strings(c *Column, offsets uint64) error {
	b := r.take(offsets * 4)
	data := r.take(uint64(r.u32()))
	if r.err != nil {
		return r.err
	}
	c.StrOff = make([]uint32, offsets)
	prev := uint32(0)
	for i := range c.StrOff {
		off := binary.LittleEndian.Uint32(b[i*4:])
		if (i == 0 && off != 0) || off < prev {
			return fmt.Errorf("table decode: invalid string offsets in column %q", c.Name)
		}
		c.StrOff[i], prev = off, off
	}
	if uint64(prev) != uint64(len(data)) {
		return fmt.Errorf("table decode: column %q has %d string bytes, offsets end at %d", c.Name, len(data), prev)
	}
	c.StrData = append([]byte{}, data...)
	return nil
}
