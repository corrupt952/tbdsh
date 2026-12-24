package table

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

func (t *Table) PrintFormatted(w io.Writer, maxRows int, format string, colorTTY bool, rawUnits bool) error {
	total := t.RowCount()
	limit := total
	if maxRows > 0 && maxRows < limit {
		limit = maxRows
	}
	var bw *bufio.Writer
	if limit > 64 {
		bw = bufio.NewWriterSize(w, 64*1024)
	} else {
		bw = bufio.NewWriter(w)
	}

	var err error
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "table":
		err = t.printTable(bw, limit, total, colorTTY, rawUnits)
	case "json", "ndjson", "jsonl":
		err = t.printJSON(bw, limit)
	case "ltsv":
		err = t.printLTSV(bw, limit)
	case "csv":
		err = t.printCSV(bw, limit)
	case "tsv":
		err = t.printTSV(bw, limit)
	case "md", "markdown":
		err = t.printMarkdown(bw, limit, rawUnits)
	default:
		return fmt.Errorf("unknown output format: %q", format)
	}
	if err != nil {
		return err
	}
	return bw.Flush()
}

func isRightAligned(c *Column) bool {
	return c.Type == ColI64 || c.Type == ColF64
}

func cellText(c *Column, row int, rawUnits bool) string {
	if c.IsNull(row) {
		return "null"
	}
	if rawUnits {
		return c.CellRawString(row)
	}
	return c.CellDisplayString(row)
}
