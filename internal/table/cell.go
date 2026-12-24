package table

import "strconv"

func (c *Column) appendRawBytes(dst []byte, row int) []byte {
	if c.IsNull(row) {
		return dst
	}
	switch c.Type {
	case ColI64:
		if c.Unit == UnitTimestamp {
			return append(dst, FormatTimestamp(c.I64[row])...)
		}
		return strconv.AppendInt(dst, c.I64[row], 10)
	case ColF64:
		if c.Unit == UnitTimestamp {
			return append(dst, FormatTimestamp(int64(c.F64[row]))...)
		}
		return strconv.AppendFloat(dst, c.F64[row], 'g', -1, 64)
	case ColBool:
		return strconv.AppendBool(dst, c.Bool[row])
	case ColStr:
		return append(dst, c.StrData[c.StrOff[row]:c.StrOff[row+1]]...)
	default:
		return dst
	}
}

func (c *Column) CellRawString(row int) string {
	if c.IsNull(row) {
		return ""
	}
	switch c.Type {
	case ColI64:
		if c.Unit == UnitTimestamp {
			return FormatTimestamp(c.I64[row])
		}
		return strconv.FormatInt(c.I64[row], 10)
	case ColF64:
		if c.Unit == UnitTimestamp {
			return FormatTimestamp(int64(c.F64[row]))
		}
		return strconv.FormatFloat(c.F64[row], 'g', -1, 64)
	case ColBool:
		return strconv.FormatBool(c.Bool[row])
	case ColStr:
		return c.StrAt(row)
	default:
		return ""
	}
}

func (c *Column) CellDisplayString(row int) string {
	if c.IsNull(row) {
		return ""
	}
	switch c.Type {
	case ColI64:
		if s, ok := c.Unit.format(c.I64[row]); ok {
			return s
		}
	case ColF64:
		if s, ok := c.Unit.format(int64(c.F64[row])); ok {
			return s
		}
		return strconv.FormatFloat(c.F64[row], 'f', 2, 64)
	}
	return c.CellRawString(row)
}
