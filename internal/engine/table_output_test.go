package engine

import (
	"bytes"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestTableOutput_WideAndMultilineCells_KeepsOneLinePerRow(t *testing.T) {
	tbl := table.New()
	tbl.AddCol("name", table.ColStr)
	tbl.AddCol("size", table.ColI64)
	tbl.Cols[0].PushString("日本語.txt")
	tbl.Cols[1].PushI64(42)
	tbl.Cols[0].PushString("a\nb")
	tbl.Cols[1].PushI64(7)

	var buf bytes.Buffer
	if err := tbl.PrintFormatted(&buf, 0, "table", false, false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 4 || !strings.Contains(lines[3], "a↵b") {
		t.Fatalf("output:\n%s", buf.String())
	}
}
