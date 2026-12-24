package table

import (
	"bufio"
	"encoding/json"
	"math"
	"strconv"
)

func (t *Table) appendJSONRows(dst []byte, prefixes [][]byte, start, end int) ([]byte, error) {
	emptyCols := len(t.Cols) == 0
	for r := start; r < end; r++ {
		if emptyCols {
			dst = append(dst, '{')
		}
		for ci := range t.Cols {
			dst = append(dst, prefixes[ci]...)
			var err error
			if dst, err = appendJSONValue(dst, &t.Cols[ci], r); err != nil {
				return nil, err
			}
		}
		dst = append(dst, '}', '\n')
	}
	return dst, nil
}

func (t *Table) printJSON(w *bufio.Writer, limit int) error {
	prefixes := make([][]byte, len(t.Cols))
	for ci := range t.Cols {
		keyBytes, err := json.Marshal(t.Cols[ci].Name)
		if err != nil {
			return err
		}
		prefix := make([]byte, 0, len(keyBytes)+2)
		if ci == 0 {
			prefix = append(prefix, '{')
		} else {
			prefix = append(prefix, ',')
		}
		prefix = append(prefix, keyBytes...)
		prefix = append(prefix, ':')
		prefixes[ci] = prefix
	}
	if limit >= parallelFormatThreshold {
		return writeRowsParallel(w, limit, func(start, end int) ([]byte, error) {
			buf := make([]byte, 0, (end-start)*(len(t.Cols)*18+4))
			return t.appendJSONRows(buf, prefixes, start, end)
		})
	}
	buf := make([]byte, 0, 4096)
	for r := 0; r < limit; r++ {
		var err error
		if buf, err = t.appendJSONRows(buf, prefixes, r, r+1); err != nil {
			return err
		}
		if len(buf) >= formatFlushThreshold {
			if _, err := w.Write(buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
	}
	if len(buf) > 0 {
		_, err := w.Write(buf)
		return err
	}
	return nil
}

func appendJSONValue(dst []byte, c *Column, row int) ([]byte, error) {
	if c.IsNull(row) {
		return append(dst, "null"...), nil
	}
	switch c.Type {
	case ColI64:
		return strconv.AppendInt(dst, c.I64[row], 10), nil
	case ColF64:
		v := c.F64[row]
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return append(dst, "null"...), nil
		}
		return strconv.AppendFloat(dst, v, 'g', -1, 64), nil
	case ColBool:
		return strconv.AppendBool(dst, c.Bool[row]), nil
	case ColStr:
		raw := c.StrData[c.StrOff[row]:c.StrOff[row+1]]
		if isPlainJSONASCII(raw) {
			dst = append(dst, '"')
			dst = append(dst, raw...)
			return append(dst, '"'), nil
		}
		b, err := json.Marshal(string(raw))
		if err != nil {
			return dst, err
		}
		return append(dst, b...), nil
	}
	return dst, nil
}

func isPlainJSONASCII(raw []byte) bool {
	for _, b := range raw {
		if b < 0x20 || b >= 0x7f || b == '"' || b == '\\' || b == '<' || b == '>' || b == '&' {
			return false
		}
	}
	return true
}
