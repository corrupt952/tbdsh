package table

import (
	"bufio"
	"fmt"
	"strings"
)

func (t *Table) appendLTSVRows(dst []byte, labels [][]byte, start, end int) []byte {
	for r := start; r < end; r++ {
		written := 0
		for ci := range t.Cols {
			c := &t.Cols[ci]
			if c.IsNull(r) {
				continue
			}
			if written > 0 {
				dst = append(dst, '\t')
			}
			dst = append(dst, labels[ci]...)
			if c.Type == ColStr {
				dst = appendEscapedControls(dst, c.StrData[c.StrOff[r]:c.StrOff[r+1]])
			} else {
				dst = c.appendRawBytes(dst, r)
			}
			written++
		}
		dst = append(dst, '\n')
	}
	return dst
}

func (t *Table) printLTSV(w *bufio.Writer, limit int) error {
	labels := make([][]byte, len(t.Cols))
	for i := range t.Cols {
		if name := t.Cols[i].Name; name == "" || strings.ContainsAny(name, ":\t\r\n") {
			return fmt.Errorf("ltsv: column name %q cannot be used as a label", name)
		}
		labels[i] = []byte(t.Cols[i].Name + ":")
	}
	if limit >= parallelFormatThreshold {
		return writeRowsParallel(w, limit, func(start, end int) ([]byte, error) {
			buf := make([]byte, 0, (end-start)*(len(t.Cols)*16+2))
			return t.appendLTSVRows(buf, labels, start, end), nil
		})
	}
	buf := make([]byte, 0, 4096)
	for r := 0; r < limit; r++ {
		buf = t.appendLTSVRows(buf, labels, r, r+1)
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
