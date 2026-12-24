package table

import (
	"bufio"
	"strings"
)

func (t *Table) printMarkdown(w *bufio.Writer, limit int, rawUnits bool) error {
	if len(t.Cols) == 0 {
		return nil
	}
	_, _ = w.WriteString("|")
	for i := range t.Cols {
		_, _ = w.WriteString(" " + escapeMD(t.Cols[i].Name) + " |")
	}
	_ = w.WriteByte('\n')

	_, _ = w.WriteString("|")
	for i := range t.Cols {
		if isRightAligned(&t.Cols[i]) {
			_, _ = w.WriteString(" ---: |")
		} else {
			_, _ = w.WriteString(" --- |")
		}
	}
	_ = w.WriteByte('\n')

	for r := 0; r < limit; r++ {
		_, _ = w.WriteString("|")
		for ci := range t.Cols {
			s := cellText(&t.Cols[ci], r, rawUnits)
			_, _ = w.WriteString(" " + escapeMD(s) + " |")
		}
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
	}
	return nil
}

var markdownEscaper = strings.NewReplacer("|", "\\|", "\n", " ", "\r", "")

func escapeMD(s string) string {
	if !strings.ContainsAny(s, "|\n\r") {
		return s
	}
	return markdownEscaper.Replace(s)
}
