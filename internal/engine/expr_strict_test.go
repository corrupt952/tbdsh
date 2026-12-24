package engine

import (
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestExprArithmetic_IntegerOverflow_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n2\n"})
	for query, message := range map[string]string{
		"open n.csv | derive v = 9223372036854775807 + x":        `derive: column "v": integer overflow in + of x`,
		"open n.csv | derive v = 0 - 9223372036854775807 - x":    `integer overflow in - of x`,
		"open n.csv | derive v = x * 9223372036854775807":        `integer overflow in * of x`,
		"open n.csv | derive v = -(1 - 9223372036854775807 - x)": `integer overflow in - of x`,
		"open n.csv | update x = x + 9223372036854775807":        `update: column "x": integer overflow in + of x`,
		"open n.csv | where x * 9223372036854775807 > 0":         `where: integer overflow in * of x`,
	} {
		assertQueryFails(t, s, query, message)
	}
	assertColumn(t, s, "open n.csv | derive v = 9223372036854775805 + x", "v", "9223372036854775807")
}

func TestAggSum_IntegerOverflow_FailsOnBothPaths(t *testing.T) {
	s := operatorSession(t, map[string]string{
		"over.csv":  "k,v\na,9223372036854775807\na,1\n",
		"back.csv":  "k,v\na,9223372036854775807\na,1\na,-1\n",
		"under.csv": "v\n-9223372036854775808\n-1\n",
	})
	for _, query := range []string{
		"open over.csv | agg sum(v)",
		"open over.csv | agg sum(v) by k",
		"open over.csv | take 5 | agg sum(v)",
		"open under.csv | agg sum(v)",
	} {
		assertQueryFails(t, s, query, "agg: integer overflow in sum(v)")
	}
	assertColumn(t, s, "open back.csv | agg sum(v)", "sum_v", "9223372036854775807")
	assertColumn(t, s, "open back.csv | take 5 | agg sum(v)", "sum_v", "9223372036854775807")
	assertColumn(t, s, "open over.csv | agg avg(v)", "avg_v", "4.611686018427388e+18")
}

func TestExprIdentifier_NeitherColumnNorVariable_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows, "header.csv": "x\n", "none.ndjson": ""})
	for _, query := range []string{
		"open n.csv | where nosuch > 1",
		"open n.csv | where nosuch > 1 | agg count()",
		"open n.csv | derive v = nosuch + 1",
		"open n.csv | derive v = coalesce(x, nosuch)",
		"open n.csv | update x = nosuch",
		"open n.csv | where x > $nosuch",
		"open header.csv | where nosuch > 1",
	} {
		assertQueryFails(t, s, query, `unknown column or variable`)
	}
	for _, query := range []string{"open none.ndjson | where nosuch > 1", "open none.ndjson | derive v = nosuch"} {
		if n := evalTable(t, s, query).RowCount(); n != 0 {
			t.Errorf("%s: rows = %d, want 0", query, n)
		}
	}
}

func TestExprUnits_OneSidedOrEqualUnits_AreKept(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	for expression, want := range map[string]struct {
		text string
		unit table.DisplayUnit
	}{
		"1h % 7m":       {"240000000000", table.UnitDuration},
		"1KiB * 1.5":    {"1536", table.UnitBytes},
		"1.5 * 1KiB":    {"1536", table.UnitBytes},
		"2 * 1KiB":      {"2048", table.UnitBytes},
		"1KiB * 1KiB":   {"1048576", table.UnitNone},
		"1KiB / 2":      {"512", table.UnitBytes},
		"1KiB / 1KiB":   {"1", table.UnitNone},
		"2048 / 1KiB":   {"2", table.UnitNone},
		"1KiB + 0.5":    {"1024.5", table.UnitBytes},
		"0.5 - 1KiB":    {"-1023.5", table.UnitBytes},
		"-(1KiB * 1.5)": {"-1536", table.UnitBytes},
	} {
		got := evalTable(t, s, "open n.csv | derive v = "+expression)
		if text, unit := got.Cols[1].CellRawString(0), got.Cols[1].Unit; text != want.text || unit != want.unit {
			t.Errorf("%s = %s %q, want %s %q", expression, text, unit, want.text, want.unit)
		}
	}
}

func TestExprUnits_DifferentUnits_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	for _, expression := range []string{
		"1KiB + 1h",
		"1KiB - 1h",
		"1KiB % 1h",
		"1KiB < 1h",
		"1KiB == 1h",
		`1h - timestamp("2026-01-02T03:04:05Z")`,
		`timestamp("2026-01-02T03:04:05Z") > 1h`,
	} {
		assertQueryFails(t, s, "open n.csv | derive v = "+expression, "cannot combine")
	}
}

func TestExprOrdering_StringAgainstNumber_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "s,n\nabc,1\n10,2\n9,3\n"})
	for _, query := range []string{
		"open n.csv | where s > 5",
		"open n.csv | where 5 <= s",
		"open n.csv | where s < n",
		`open n.csv | where n >= "abc"`,
		"open n.csv | derive v = s > 5",
		"open n.csv | where s > 5 | agg count()",
	} {
		assertQueryFails(t, s, query, "int(s) or float(s)")
	}
	assertQueryFails(t, s, "open n.csv | where s > 5", "column s")
	assertColumn(t, s, "open n.csv | where int(s) > 5", "s", "10", "9")
	assertColumn(t, s, "open n.csv | where float(s) > 9.5", "s", "10")
	assertColumn(t, s, "open n.csv | where s == 10", "s", "10")
	assertColumn(t, s, "open n.csv | where s != 10", "s", "abc", "9")
	assertColumn(t, s, `open n.csv | where s > "5"`, "s", "abc", "9")
}

func TestUpdate_FunctionResult_DoesNotInheritUnit(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	for query, want := range map[string]struct {
		text string
		unit table.DisplayUnit
	}{
		`derive v = timestamp("2026-01-02T03:04:05Z") | update v = year(v)`: {"2026", table.UnitNone},
		`derive v = 1KiB | update v = len(str(v))`:                          {"4", table.UnitNone},
		`derive v = 1KiB | update v = int(v)`:                               {"1024", table.UnitBytes},
		`derive v = 1KiB | update v = coalesce(v, 0)`:                       {"1024", table.UnitBytes},
		`derive v = 1KiB | update v = v * 2`:                                {"2048", table.UnitBytes},
		`derive v = 1KiB | update v = 5`:                                    {"5", table.UnitBytes},
	} {
		got := evalTable(t, s, "open n.csv | "+query)
		if text, unit := got.Cols[1].CellRawString(0), got.Cols[1].Unit; text != want.text || unit != want.unit {
			t.Errorf("%s = %s %q, want %s %q", query, text, unit, want.text, want.unit)
		}
	}
}

func TestDrop_UnknownColumn_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertQueryFails(t, s, "open n.csv | drop nosuch", `drop: unknown column "nosuch"`)
}

func TestRename_CollidingNames_FailAndSwapWorks(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "a,b\n1,2\n"})
	for query, message := range map[string]string{
		"open n.csv | rename a b":     `rename: duplicate column name "b"`,
		"open n.csv | rename a x b x": `rename: duplicate column name "x"`,
		"open n.csv | rename a x a y": `rename: column "a" renamed twice`,
		"open n.csv | rename a=x b=x": `rename: duplicate column name "x"`,
	} {
		assertQueryFails(t, s, query, message)
	}
	assertColumn(t, s, "open n.csv | rename a b b a", "b", "1")
	assertColumn(t, s, "open n.csv | rename a b b a", "a", "2")
}

func TestWhere_LiteralsOfDifferentUnits_FailOnBothPaths(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	for _, query := range []string{"open n.csv | where 1KiB < 1h", "open n.csv | where 1KiB == 1h | agg count()"} {
		assertQueryFails(t, s, query, "cannot combine")
	}
}
