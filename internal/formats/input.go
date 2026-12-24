package formats

import (
	"bytes"
	"io"
	"os"

	"github.com/corrupt952/tbdsh/internal/table"
)

func ReadAllPrealloc(r io.Reader) ([]byte, error) {
	if f, ok := r.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
			size := st.Size()
			buf := make([]byte, size)
			n, err := io.ReadFull(f, buf)
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return buf[:n], nil
			}
			if err != nil {
				return nil, err
			}
			var extra [1]byte
			m, err := f.Read(extra[:])
			if err == io.EOF && m == 0 {
				return buf, nil
			}
			if err != nil && err != io.EOF {
				return nil, err
			}
			if m > 0 {
				buf = append(buf, extra[0])
			}
			if err == io.EOF {
				return buf, nil
			}
			rest, err := io.ReadAll(f)
			if err != nil {
				return nil, err
			}
			return append(buf, rest...), nil
		}
	}
	if br, ok := r.(*bytes.Reader); ok {
		buf := make([]byte, br.Len())
		n, err := io.ReadFull(br, buf)
		if err == nil || err == io.EOF || err == io.ErrUnexpectedEOF {
			return buf[:n], nil
		}
		return nil, err
	}
	return io.ReadAll(r)
}

func trimBOM(data []byte) []byte {
	return bytes.TrimPrefix(data, []byte("\ufeff"))
}

func nextLine(data []byte) (line, rest []byte) {
	if nl := bytes.IndexByte(data, '\n'); nl >= 0 {
		line, rest = data[:nl], data[nl+1:]
	} else {
		line = data
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	return line, rest
}

func TableFromLines(data []byte) *table.Table {
	tbl := table.New()
	col := tbl.AddCol("line", table.ColStr)
	rem := trimBOM(data)
	for len(rem) > 0 {
		var line []byte
		line, rem = nextLine(rem)
		col.PushString(string(line))
	}
	return tbl
}
