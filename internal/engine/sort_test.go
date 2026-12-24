package engine

import (
	"context"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

const nanRows = `open n.csv | derive v = if(x == 2, float("nan"), float(x))`

func TestSort_NaNValue_OrdersConsistently(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, nanRows+` | sort v`, "x", "2", "1", "3")
	assertColumn(t, s, nanRows+` | sort v desc`, "x", "3", "1", "2")
}

func TestAgg_NaNValue_PropagatesToMinAndMax(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for _, nanAt := range []string{"1", "2", "3"} {
		query := `open n.csv | derive v = if(x == ` + nanAt + `, float("nan"), float(x)) | agg lo=min(v) hi=max(v)`
		assertColumn(t, s, query, "lo", "NaN")
		assertColumn(t, s, query, "hi", "NaN")
	}
}

func TestSort_NullsAndTies_NullsLastAndStable(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.csv": "k,v,id\nb,2,1\na,,2\nb,1,3\na,3,4\n,2,5\n"})
	assertColumn(t, s, "open g.csv | sort v", "id", "3", "1", "5", "4", "2")
	assertColumn(t, s, "open g.csv | sort v desc", "id", "4", "1", "5", "3", "2")
	assertColumn(t, s, "open g.csv | sort -r v", "id", "4", "1", "5", "3", "2")
	assertColumn(t, s, "open g.csv | sort k desc v", "id", "3", "1", "4", "2", "5")
}

func TestSort_UnknownColumn_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertQueryFails(t, s, "open n.csv | sort nosuch", `sort: unknown column "nosuch"`)
}

func TestSortTake_MatchesFullSortAcrossTypesNullsNaNsAndTies(t *testing.T) {
	csv := "id,i,f,s,b\n"
	for r := 0; r < 400; r++ {
		iStr := ""
		if r%7 != 0 {
			iStr = string(rune('0' + (r % 5)))
			if r%3 == 0 {
				iStr = "-" + iStr
			}
		}
		fStr := ""
		if r%11 != 0 {
			switch r % 4 {
			case 0:
				fStr = "-0.0"
			case 1:
				fStr = "0.0"
			case 2:
				fStr = "-1.5"
			case 3:
				fStr = "2.5"
			}
		}
		bStr := ""
		if r%9 != 0 {
			if r%2 == 0 {
				bStr = "true"
			} else {
				bStr = "false"
			}
		}
		sStr := ""
		if r%13 != 0 {
			sStr = string(rune('a' + (r % 6)))
		}
		csv += fmtInt(r) + "," + iStr + "," + fStr + "," + sStr + "," + bStr + "\n"
	}
	s := operatorSession(t, map[string]string{"t.csv": csv})
	for _, spec := range []string{"i", "-r i", "f", "-r f", "s", "-r s", "b", "-r b", "s -r i", "-r b f"} {
		for _, k := range []string{"0", "1", "10", "50", "500"} {
			fused, code1, err1 := s.EvalString(context.Background(), "open t.csv | sort "+spec+" | take "+k)
			if err1 != nil || code1 != 0 {
				t.Fatalf("fused sort %s | take %s: code=%d err=%v", spec, k, code1, err1)
			}
			full, code2, err2 := s.EvalString(context.Background(), "open t.csv | sort "+spec+" | skip 0 | take "+k)
			if err2 != nil || code2 != 0 {
				t.Fatalf("full sort %s | take %s: code=%d err=%v", spec, k, code2, err2)
			}
			if !tablesEqual(fused, full) {
				t.Fatalf("sort %s | take %s mismatch", spec, k)
			}
		}
	}
}

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func tablesEqual(a, b *table.Table) bool {
	if a.RowCount() != b.RowCount() || len(a.Cols) != len(b.Cols) {
		return false
	}
	for ci := range a.Cols {
		ca, cb := &a.Cols[ci], &b.Cols[ci]
		if ca.Name != cb.Name || ca.Type != cb.Type {
			return false
		}
		for r := 0; r < a.RowCount(); r++ {
			if ca.IsNull(r) != cb.IsNull(r) || ca.CellRawString(r) != cb.CellRawString(r) {
				return false
			}
		}
	}
	return true
}
