package table

import (
	"bufio"
	"unicode"
	"unicode/utf8"
)

const formatFlushThreshold = 60 * 1024

func csvFieldNeedsQuotes(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	if len(b) == 2 && b[0] == '\\' && b[1] == '.' {
		return true
	}
	switch b[0] {
	case ' ', '\t', '\v', '\f', '\r', '\n':
		return true
	}
	if b[0] >= utf8.RuneSelf {
		if r, _ := utf8.DecodeRune(b); unicode.IsSpace(r) {
			return true
		}
	}
	for _, c := range b {
		if c == ',' || c == '"' || c == '\r' || c == '\n' {
			return true
		}
	}
	return false
}

func appendCSVBytes(dst, field []byte, singleCol bool) []byte {
	if len(field) == 0 {
		if singleCol {
			return append(dst, '"', '"')
		}
		return dst
	}
	if !csvFieldNeedsQuotes(field) {
		return append(dst, field...)
	}
	dst = append(dst, '"')
	for _, c := range field {
		if c == '"' {
			dst = append(dst, '"', '"')
		} else {
			dst = append(dst, c)
		}
	}
	return append(dst, '"')
}

func (t *Table) appendCSVRows(dst []byte, start, end int, singleCol bool) []byte {
	for r := start; r < end; r++ {
		for ci := range t.Cols {
			if ci > 0 {
				dst = append(dst, ',')
			}
			c := &t.Cols[ci]
			if c.IsNull(r) {
				if singleCol {
					dst = append(dst, '"', '"')
				}
				continue
			}
			if c.Type == ColStr {
				dst = appendCSVBytes(dst, c.StrData[c.StrOff[r]:c.StrOff[r+1]], singleCol)
			} else {
				dst = c.appendRawBytes(dst, r)
			}
		}
		dst = append(dst, '\n')
	}
	return dst
}

func (t *Table) printCSV(w *bufio.Writer, limit int) error {
	singleCol := len(t.Cols) == 1
	header := make([]byte, 0, len(t.Cols)*12+1)
	for ci := range t.Cols {
		if ci > 0 {
			header = append(header, ',')
		}
		header = appendCSVBytes(header, []byte(t.Cols[ci].Name), singleCol)
	}
	header = append(header, '\n')
	if _, err := w.Write(header); err != nil {
		return err
	}
	if limit >= parallelFormatThreshold {
		return writeRowsParallel(w, limit, func(start, end int) ([]byte, error) {
			buf := make([]byte, 0, (end-start)*len(t.Cols)*10)
			return t.appendCSVRows(buf, start, end, singleCol), nil
		})
	}
	buf := make([]byte, 0, 4096)
	for r := 0; r < limit; r++ {
		buf = t.appendCSVRows(buf, r, r+1, singleCol)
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

func appendEscapedControls(dst, raw []byte) []byte {
	start := 0
	for i, c := range raw {
		var esc byte
		switch c {
		case '\t':
			esc = 't'
		case '\n':
			esc = 'n'
		case '\r':
			esc = 'r'
		default:
			continue
		}
		dst = append(dst, raw[start:i]...)
		dst = append(dst, '\\', esc)
		start = i + 1
	}
	return append(dst, raw[start:]...)
}

func (t *Table) appendTSVRows(dst []byte, start, end int) []byte {
	for r := start; r < end; r++ {
		for ci := range t.Cols {
			if ci > 0 {
				dst = append(dst, '\t')
			}
			c := &t.Cols[ci]
			if c.IsNull(r) {
				continue
			}
			if c.Type == ColStr {
				dst = appendEscapedControls(dst, c.StrData[c.StrOff[r]:c.StrOff[r+1]])
			} else {
				dst = c.appendRawBytes(dst, r)
			}
		}
		dst = append(dst, '\n')
	}
	return dst
}

func (t *Table) printTSV(w *bufio.Writer, limit int) error {
	header := make([]byte, 0, len(t.Cols)*12+1)
	for i := range t.Cols {
		if i > 0 {
			header = append(header, '\t')
		}
		header = appendEscapedControls(header, []byte(t.Cols[i].Name))
	}
	header = append(header, '\n')
	if _, err := w.Write(header); err != nil {
		return err
	}
	if limit >= parallelFormatThreshold {
		return writeRowsParallel(w, limit, func(start, end int) ([]byte, error) {
			buf := make([]byte, 0, (end-start)*len(t.Cols)*10)
			return t.appendTSVRows(buf, start, end), nil
		})
	}
	buf := make([]byte, 0, 4096)
	for r := 0; r < limit; r++ {
		buf = t.appendTSVRows(buf, r, r+1)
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
