package engine

import (
	"reflect"
	"testing"
)

const pairRows = "k,v\nb,2\na,\nb,2\na,3\n,9\n"

func TestSelectDropRename_Columns_ChangeSchema(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.csv": pairRows})
	for query, want := range map[string][]string{
		"open g.csv | select v k":           {"v", "k"},
		"open g.csv | drop k":               {"v"},
		"open g.csv | rename k key v=value": {"key", "value"},
	} {
		if got := columnNames(evalTable(t, s, query)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: columns = %v, want %v", query, got, want)
		}
	}
	assertQueryFails(t, s, "open g.csv | select nosuch", `select: unknown column "nosuch"`)
	assertQueryFails(t, s, "open g.csv | rename nosuch z", `rename: unknown column "nosuch"`)
	assertQueryFails(t, s, "open g.csv | rename k", "rename: expected")
}

func TestDistinct_AllOrSelectedColumns_KeepsFirstRow(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.csv": pairRows})
	assertColumn(t, s, "open g.csv | distinct", "v", "2", "null", "3", "9")
	assertColumn(t, s, "open g.csv | distinct k", "v", "2", "null", "9")
	assertQueryFails(t, s, "open g.csv | distinct nosuch", `distinct: unknown column "nosuch"`)
}

func TestTakeSkip_Boundaries_ClampToRowCount(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, "open n.csv | take 0", "x")
	assertColumn(t, s, "open n.csv | take 3", "x", "1", "2", "3")
	assertColumn(t, s, "open n.csv | take 100", "x", "1", "2", "3")
	assertColumn(t, s, "open n.csv | skip 0", "x", "1", "2", "3")
	assertColumn(t, s, "open n.csv | skip 3", "x")
	assertColumn(t, s, "open n.csv | skip 100", "x")
	for query, message := range map[string]string{
		"open n.csv | take -1": `take: invalid count "-1"`,
		"open n.csv | take":    "take: expected count",
		"open n.csv | skip x":  `skip: invalid count "x"`,
	} {
		assertQueryFails(t, s, query, message)
	}
}

func TestTranspose_WithAndWithoutHeaderRow_SwapsAxes(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.csv": "k,v,w\nb,2,x\nb,,y\n,3,z\n"})
	assertColumn(t, s, "open g.csv | transpose", "r1", "b", "null", "y")
	assertColumn(t, s, "open g.csv | transpose --header-row", "k", "v", "w")
	assertColumn(t, s, "open g.csv | transpose --header-row", "b_1", "null", "y")
	assertColumn(t, s, "open g.csv | transpose --header-row", "r2", "3", "z")
}

func TestOperators_EmptyInput_ReturnEmptyOutput(t *testing.T) {
	s := operatorSession(t, map[string]string{"e.csv": "x,y\n"})
	for _, stage := range []string{
		"where x == 1", "derive z = 1", "update x = 2", "sort x", "distinct", "take 1", "skip 1",
		"select x", "drop y", "flatten x", "join e.csv on x", "agg count() by x", "get x", "each echo hi",
	} {
		if n := evalTable(t, s, "open e.csv | "+stage).RowCount(); n != 0 {
			t.Errorf("%s: rows = %d, want 0", stage, n)
		}
	}
}
