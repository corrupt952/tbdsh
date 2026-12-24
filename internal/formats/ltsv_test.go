package formats

import (
	"fmt"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestParseLTSVTable_MultiChunkEdgeCases(t *testing.T) {
	var b strings.Builder
	b.WriteString("\ufeff")
	for i := 0; i < 4000; i++ {
		switch {
		case i == 0:
			b.WriteString("a:1\tb:true\tc:1.5\n")
		case i == 1:
			b.WriteString("empty1:\tempty2:\n")
		case i == 2:
			b.WriteString("bad\t:nolabel\ta:2\tb:false\tc:2.5\n")
		case i == 2500:
			b.WriteString("a:not_an_int\tb:true\tc:3.5\td:late_col\n")
		case i%17 == 0:
			fmt.Fprintf(&b, "a:bad\ta:%d\tb:true\tc:%d.25\r\n", i, i)
		case i%19 == 0:
			fmt.Fprintf(&b, "a:%d\ta:\tb:false\r\n", i)
		default:
			fmt.Fprintf(&b, "a:%d\tb:true\tc:%d\n", i, i)
		}
	}

	tbl, err := ParseLTSVTable([]byte(b.String()))
	if err != nil {
		t.Fatalf("ParseLTSVTable: %v", err)
	}
	if tbl.RowCount() != 3999 {
		t.Fatalf("rows = %d, want 3999", tbl.RowCount())
	}
	wantNames := []string{"a", "b", "c", "d"}
	if len(tbl.Cols) != len(wantNames) {
		t.Fatalf("cols = %d, want %d", len(tbl.Cols), len(wantNames))
	}
	for i, name := range wantNames {
		if tbl.Cols[i].Name != name {
			t.Fatalf("col %d name = %q, want %q", i, tbl.Cols[i].Name, name)
		}
	}
	if tbl.Cols[0].Type != table.ColStr {
		t.Fatalf("col a type = %v, want ColStr", tbl.Cols[0].Type)
	}
	if tbl.Cols[1].Type != table.ColBool {
		t.Fatalf("col b type = %v, want ColBool", tbl.Cols[1].Type)
	}
	if tbl.Cols[2].Type != table.ColF64 {
		t.Fatalf("col c type = %v, want ColF64", tbl.Cols[2].Type)
	}
	if tbl.Cols[3].Type != table.ColStr {
		t.Fatalf("col d type = %v, want ColStr", tbl.Cols[3].Type)
	}
	if got := tbl.Cols[0].StrAt(2499); got != "not_an_int" {
		t.Fatalf("a[2499] = %q, want not_an_int", got)
	}
	if got := tbl.Cols[3].StrAt(2499); got != "late_col" {
		t.Fatalf("d[2499] = %q, want late_col", got)
	}
	if !tbl.Cols[3].IsNull(0) {
		t.Fatalf("d[0] should be null")
	}
	if !tbl.Cols[0].IsNull(18) {
		t.Fatalf("a[18] (row i=19 duplicate empty) should be null")
	}
	if got := tbl.Cols[0].StrAt(16); got != "17" {
		t.Fatalf("a[16] (row i=17 duplicate last-wins) = %q, want 17", got)
	}
}

func TestParseLTSVTable_NegativeZeroWidensToNegativeFloatZero(t *testing.T) {
	var b strings.Builder
	b.WriteString("k:-0\n")
	for i := 0; i < 400; i++ {
		b.WriteString("k:1\n")
	}
	b.WriteString("k:1.5\n")
	tbl, err := ParseLTSVTable([]byte(b.String()))
	if err != nil {
		t.Fatalf("ParseLTSVTable: %v", err)
	}
	if tbl.Cols[0].Type != table.ColF64 {
		t.Fatalf("type = %v, want ColF64", tbl.Cols[0].Type)
	}
	if got := tbl.Cols[0].CellRawString(0); got != "-0" {
		t.Fatalf("row 0 = %q, want -0", got)
	}
}
