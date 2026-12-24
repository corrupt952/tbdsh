package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func operatorSession(t *testing.T, files map[string]string) *Session {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return newFusedTestSession(t, dir)
}

func cellStrings(t *testing.T, tbl *table.Table, name string) []string {
	t.Helper()
	ci := tbl.FindCol(name)
	if ci < 0 {
		t.Fatalf("no column %q in %v", name, columnNames(tbl))
	}
	out := make([]string, tbl.RowCount())
	for r := range out {
		if tbl.Cols[ci].IsNull(r) {
			out[r] = "null"
		} else {
			out[r] = tbl.Cols[ci].CellRawString(r)
		}
	}
	return out
}

func assertColumn(t *testing.T, s *Session, query, column string, want ...string) {
	t.Helper()
	got := cellStrings(t, evalTable(t, s, query), column)
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: column %s = %q, want %q", query, column, got, want)
	}
}

func assertQueryFails(t *testing.T, s *Session, query, message string) {
	t.Helper()
	_, code, err := s.EvalString(context.Background(), query)
	if code == 0 || err == nil || !strings.Contains(err.Error(), message) {
		t.Errorf("%s: code=%d err=%v, want failure containing %q", query, code, err, message)
	}
}

const threeRows = "x\n1\n2\n3\n"

func TestExprCompare_NaNOperand_OnlyNotEqualHolds(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for _, op := range []string{"==", "<", "<=", ">", ">="} {
		assertColumn(t, s, `open n.csv | where float("nan") `+op+` x`, "x")
		assertColumn(t, s, `open n.csv | where x `+op+` float("nan")`, "x")
	}
	assertColumn(t, s, `open n.csv | where float("nan") != x`, "x", "1", "2", "3")
	assertColumn(t, s, `open n.csv | derive v = float("nan") | where v == v`, "x")
}

func TestExprConversion_UnrepresentableNumber_IsNull(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	for _, source := range []string{
		`int(float("nan"))`,
		`int(float("inf"))`,
		`int("1e30")`,
		`int("-inf")`,
		`int("9223372036854775808")`,
		`float("1e30") % 3`,
		`duration(float("inf"))`,
		`duration(float("nan"))`,
	} {
		assertColumn(t, s, `open n.csv | derive v = `+source, "v", "null")
	}
	assertColumn(t, s, `open n.csv | derive v = int("-9223372036854775808")`, "v", "-9223372036854775808")
	assertColumn(t, s, `open n.csv | derive v = int("-2.9")`, "v", "-2")
}

func TestExprColumn_ConflictingUnits_DropsUnit(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	got := evalTable(t, s, `open n.csv | derive v = if(x == 1, 1KiB, 1h)`)
	if unit := got.Cols[1].Unit; unit != table.UnitNone {
		t.Errorf("unit = %q, want none", unit)
	}
	got = evalTable(t, s, `open n.csv | derive v = if(x == 1, 1KiB, 0)`)
	if unit := got.Cols[1].Unit; unit != table.UnitBytes {
		t.Errorf("unit = %q, want bytes", unit)
	}
	got = evalTable(t, s, `open n.csv | derive v = 1KiB | update v = if(x == 1, v, 1h)`)
	if unit := got.Cols[1].Unit; unit != table.UnitNone {
		t.Errorf("updated unit = %q, want none", unit)
	}
}

func TestExprArithmetic_IntegersFloatsAndZero_MatchHandComputed(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "a,b\n7,2\n-7,2\n7,0\n,3\n"})
	for expression, want := range map[string][]string{
		"a + b":   {"9", "-5", "7", "null"},
		"a - b":   {"5", "-9", "7", "null"},
		"a * b":   {"14", "-14", "0", "null"},
		"a / b":   {"3.5", "-3.5", "null", "null"},
		"a % b":   {"1", "-1", "null", "null"},
		"-a":      {"-7", "7", "-7", "null"},
		"a * 1.5": {"10.5", "-10.5", "10.5", "null"},
		"a - 0.5": {"6.5", "-7.5", "6.5", "null"},
	} {
		assertColumn(t, s, "open n.csv | derive v = "+expression, "v", want...)
	}
}

func TestExprPrecedence_ArithmeticComparisonLogic_BindInOrder(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, "open n.csv | derive v = 1 + 2 * 3 - 4 / 2", "v", "5", "5", "5")
	assertColumn(t, s, "open n.csv | derive v = (1 + 2) * 3 % 4", "v", "1", "1", "1")
	assertColumn(t, s, "open n.csv | where x == 1 or x == 2 and x > 1", "x", "1", "2")
	assertColumn(t, s, "open n.csv | where (x == 1 or x == 2) and x > 1", "x", "2")
	assertColumn(t, s, "open n.csv | where x + 1 > 2", "x", "2", "3")
}

func TestExprNull_ComparisonsAndTests_FollowNullRules(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x,y\n1,a\n,b\n"})
	assertColumn(t, s, "open n.csv | where x == null", "y")
	assertColumn(t, s, "open n.csv | where x != null", "y")
	assertColumn(t, s, "open n.csv | where x is null", "y", "b")
	assertColumn(t, s, "open n.csv | where x is not null", "y", "a")
	assertColumn(t, s, "open n.csv | derive v = x + 1", "v", "2", "null")
	assertColumn(t, s, "open n.csv | derive v = coalesce(x, 0)", "v", "1", "0")
	assertColumn(t, s, "open n.csv | derive v = coalesce(x, null)", "v", "1", "null")
	assertColumn(t, s, "open n.csv | derive v = if(x, 1, 2)", "v", "1", "2")
}

func TestExprFunctions_Strings_ReturnExpectedValues(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "s\n  Ab \n"})
	for expression, want := range map[string]string{
		`len(s)`:                 "5",
		`len("日本語")`:             "3",
		`lower(s)`:               "  ab ",
		`upper(s)`:               "  AB ",
		`trim(s)`:                "Ab",
		`str(1.5) + "x"`:         "1.5x",
		`"ab" + 1`:               "ab1",
		`"3" * "4"`:              "12",
		`trim(s) startswith "A"`: "true",
		`trim(s) endswith "A"`:   "false",
		`s contains "Ab"`:        "true",
		`contains("abc", "z")`:   "false",
		`trim(s) ~= "^A.$"`:      "true",
		`trim(s) ~= trim(s)`:     "true",
		`type(s)`:                "str",
		`type(len(s))`:           "i64",
		`type(1.5)`:              "f64",
		`type(true)`:             "bool",
		`type(null)`:             "null",
		`type(1h)`:               "duration",
		`type(1KiB)`:             "bytes",
	} {
		assertColumn(t, s, "open n.csv | derive v = "+expression, "v", want)
	}
}

func TestExprFunctions_Conversions_ReturnExpectedValues(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	for expression, want := range map[string]string{
		`int(2.9)`:                          "2",
		`int(-2.9)`:                         "-2",
		`int(" 42 ")`:                       "42",
		`int(true)`:                         "1",
		`int("abc")`:                        "null",
		`float("2.5")`:                      "2.5",
		`float("x")`:                        "null",
		`duration("1h30m")`:                 "5400000000000",
		`duration("abc")`:                   "null",
		`duration(1500)`:                    "1500",
		`timestamp("2026-01-02T03:04:05Z")`: "2026-01-02T03:04:05Z",
		`to_timestamp(1767323045)`:          "2026-01-02T03:04:05Z",
		`to_timestamp(1767323045000)`:       "2026-01-02T03:04:05Z",
		`timestamp("not a time")`:           "null",
		`year("2026-01-02T03:04:05Z")`:      "2026",
		`month("2026-01-02T03:04:05Z")`:     "1",
		`day("2026-01-02T03:04:05Z")`:       "2",
		`hour("2026-01-02T03:04:05Z")`:      "3",
		`date("2026-01-02T03:04:05Z")`:      "2026-01-02",
		`year("nope")`:                      "null",
		`json_get("{\"a\":[1,2]}", "a[1]")`: "2",
		`json_get("{\"a\":1}", "b")`:        "null",
		`json_get("not json", "b")`:         "null",
		`contains("[1,\"a\"]", 1)`:          "true",
		`contains("[1,\"a\"]", "1")`:        "false",
		`len("[1,2,3]")`:                    "3",
		`len("{\"a\":1}")`:                  "1",
		`type("[1]")`:                       "list",
		`type("{}")`:                        "record",
	} {
		assertColumn(t, s, "open n.csv | derive v = "+expression, "v", want)
	}
}

func TestExprUnits_BytesDurationTimestamp_KeepUnits(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	for expression, want := range map[string]struct {
		text string
		unit table.DisplayUnit
	}{
		`100MiB + 1KiB`:                          {"104858624", table.UnitBytes},
		`1h - 90m`:                               {"-1800000000000", table.UnitDuration},
		`timestamp("2026-01-02T03:04:05Z") + 1h`: {"2026-01-02T04:04:05Z", table.UnitTimestamp},
		`1h + timestamp("2026-01-02T03:04:05Z")`: {"2026-01-02T04:04:05Z", table.UnitTimestamp},
		`timestamp("2026-01-02T03:04:05Z") - timestamp("2026-01-02T03:04:00Z")`: {"5000000000", table.UnitDuration},
	} {
		got := evalTable(t, s, "open n.csv | derive v = "+expression)
		if text, unit := got.Cols[1].CellRawString(0), got.Cols[1].Unit; text != want.text || unit != want.unit {
			t.Errorf("%s = %s %q, want %s %q", expression, text, unit, want.text, want.unit)
		}
	}
}

func TestExprVariable_ShellVariable_IsUsedWhenNotAColumn(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, "MIN=2; open n.csv | where x >= $MIN", "x", "2", "3")
	assertColumn(t, s, "x=100; open n.csv | where x > 2", "x", "3")
}

func TestExprErrors_BadRegexFunctionAndArity_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for query, message := range map[string]string{
		`open n.csv | where x ~= "["`:               "invalid regex",
		`open n.csv | derive v = str(x) ~= "("`:     "invalid regex",
		`open n.csv | derive v = x ~= str(x) + "["`: "invalid regex",
		`open n.csv | derive v = nosuch(x)`:         "unknown function",
		`open n.csv | derive v = len()`:             "len() expects 1 argument",
		`open n.csv | derive v = json_get(x)`:       "json_get() expects 2 arguments",
		`open n.csv | derive v = if(x)`:             "if() expects 3 arguments",
		`open n.csv | derive v = x +`:               "derive:",
		`open n.csv | derive v`:                     "expected <col> = <expr>",
		`open n.csv | derive = 1`:                   "expected <col> = <expr>",
		`open n.csv | where`:                        "missing filter expression",
		`open n.csv | update`:                       "update: usage",
		`open n.csv | update x`:                     "expected <col> = <expr>",
		`open n.csv | update x =`:                   "expected <col> = <expr>",
		`open n.csv | update x = nosuch(x)`:         "unknown function",
	} {
		assertQueryFails(t, s, query, message)
	}
}

func TestUpdate_SeveralAssignments_SeeEarlierResults(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "a,b\n1,x\n"})
	assertColumn(t, s, `open n.csv | update a = a + 1, b = if(a >= 2, "y,z", "n")`, "b", "y,z")
}

func TestExprReadOnly_WhereDeriveUpdate_Run(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, "sandbox --ro { open n.csv | where x > 1 | derive y = x * 2 | update y = y + 1 }", "y", "5", "7")
}
