package engine

import (
	"context"
	"testing"
)

func TestColumnOperators_DropRenameSort_ReshapeTheTable(t *testing.T) {
	s, _, _ := newCSVSession(t)
	tbl, code, err := s.EvalString(context.Background(), `echo "name,a,b\nzeta,1,2\nalpha,3,4" | from-csv | drop b | rename name=item | sort item`)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	if tbl.FindCol("b") != -1 || tbl.FindCol("item") == -1 || tbl.Cols[tbl.FindCol("item")].StrAt(0) != "alpha" {
		t.Fatalf("columns = %+v", tbl.Cols)
	}
}

func TestSort_ReverseFlagSpellings_SortDescending(t *testing.T) {
	s, _, _ := newCSVSession(t)
	for _, line := range []string{
		`echo "n\n1\n3\n2" | from-csv | sort -r n | take 1`,
		`echo "n\n1\n3\n2" | from-csv | sort n --desc | take 1`,
	} {
		tbl, code, err := s.EvalString(context.Background(), line)
		if err != nil || code != 0 || tbl.RowCount() != 1 || tbl.Cols[0].CellRawString(0) != "3" {
			t.Errorf("%s: code=%d err=%v tbl=%v", line, code, err, tbl)
		}
	}
}
