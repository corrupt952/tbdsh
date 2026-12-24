package formats

import (
	"bytes"

	"github.com/corrupt952/tbdsh/internal/table"
)

func FormatTableBytes(tbl *table.Table, format string, rawUnits bool) ([]byte, error) {
	var buf bytes.Buffer
	if err := tbl.PrintFormatted(&buf, 0, format, false, rawUnits); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
