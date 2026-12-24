package engine

import (
	"testing"
	"time"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

func evalTestExpr(t *testing.T, tbl *table.Table, row int, exprStr string) value {
	t.Helper()
	expr, err := syntax.ParseExpr(exprStr)
	if err != nil {
		t.Fatalf("ParseExpr(%q) failed: %v", exprStr, err)
	}
	env := newExprEnv(tbl, nil)
	if err := env.precompileRegexes(expr); err != nil {
		t.Fatalf("precompileRegexes(%q) failed: %v", exprStr, err)
	}
	v, err := env.evalRow(expr, row)
	if err != nil {
		t.Fatalf("evalRow(%q) failed: %v", exprStr, err)
	}
	return v
}

func makeTypedTestTable() *table.Table {
	tbl := table.New()
	tbl.AddCol("id", table.ColI64)
	tbl.AddCol("grp", table.ColStr)
	tbl.AddColWithUnit("ts", table.ColI64, table.UnitTimestamp)
	tbl.AddColWithUnit("dur", table.ColI64, table.UnitDuration)
	tbl.AddColWithUnit("sz", table.ColI64, table.UnitBytes)
	tbl.AddCol("meta", table.ColStr)
	tbl.AddCol("tags", table.ColStr)
	tbl.AddCol("ok", table.ColBool)
	tbl.AddCol("ratio", table.ColF64)

	t0, _ := table.ParseTimestamp("2026-12-23T08:00:00Z")
	t1, _ := table.ParseTimestamp("2026-12-23T09:00:00Z")
	t2, _ := table.ParseTimestamp("2026-12-23T10:30:00Z")

	tbl.Cols[0].PushI64(1)
	tbl.Cols[1].PushString("a")
	tbl.Cols[2].PushI64(t0)
	tbl.Cols[3].PushI64(150 * int64(time.Millisecond))
	tbl.Cols[4].PushI64(1024)
	tbl.Cols[5].PushString(`{"env":"prod","a":{"b":[{"c":42}]}}`)
	tbl.Cols[6].PushString(`["x","y","z"]`)
	tbl.Cols[7].PushBool(true)
	tbl.Cols[8].PushF64(1.5)

	tbl.Cols[0].PushI64(2)
	tbl.Cols[1].PushString("a")
	tbl.Cols[2].PushI64(t1)
	tbl.Cols[3].PushI64(350 * int64(time.Millisecond))
	tbl.Cols[4].PushI64(2048)
	tbl.Cols[5].PushString(`{"env":"staging","a":{"b":[{"c":7}]}}`)
	tbl.Cols[6].PushString(`["y","z"]`)
	tbl.Cols[7].PushBool(false)
	tbl.Cols[8].PushF64(2.5)

	tbl.Cols[0].PushI64(3)
	tbl.Cols[1].PushString("b")
	tbl.Cols[2].PushI64(t2)
	tbl.Cols[3].PushI64(1000 * int64(time.Millisecond))
	tbl.Cols[4].PushI64(4096)
	tbl.Cols[5].PushString(`{"env":"dev"}`)
	tbl.Cols[6].PushString(`["x"]`)
	tbl.Cols[7].PushBool(true)
	tbl.Cols[8].PushNull()

	return tbl
}

func TestTimestampAndDurationFunctions(t *testing.T) {
	tbl := makeTypedTestTable()

	v := evalTestExpr(t, tbl, 0, `timestamp("2026-12-23T09:00:00Z")`)
	wantTS, _ := table.ParseTimestamp("2026-12-23T09:00:00Z")
	if v.kind != vkI64 || v.unit != table.UnitTimestamp || v.i64 != wantTS {
		t.Fatalf("timestamp() = %#v, want ns=%d UnitTimestamp", v, wantTS)
	}

	v = evalTestExpr(t, tbl, 0, `to_timestamp(1700000000)`)
	if v.kind != vkI64 || v.unit != table.UnitTimestamp || v.i64 != 1700000000*1e9 {
		t.Fatalf("to_timestamp(sec) = %#v", v)
	}

	v = evalTestExpr(t, tbl, 0, `duration("1m30s")`)
	if v.kind != vkI64 || v.unit != table.UnitDuration || v.i64 != 90*1e9 {
		t.Fatalf("duration(1m30s) = %#v, want 90s", v)
	}

	if got := evalTestExpr(t, tbl, 2, `year(ts)`); got.i64 != 2026 {
		t.Errorf("year(ts) = %#v, want 2026", got)
	}
	if got := evalTestExpr(t, tbl, 2, `month(ts)`); got.i64 != 12 {
		t.Errorf("month(ts) = %#v, want 12", got)
	}
	if got := evalTestExpr(t, tbl, 2, `day(ts)`); got.i64 != 23 {
		t.Errorf("day(ts) = %#v, want 23", got)
	}
	if got := evalTestExpr(t, tbl, 2, `hour(ts)`); got.i64 != 10 {
		t.Errorf("hour(ts) = %#v, want 10", got)
	}
	if got := evalTestExpr(t, tbl, 2, `date(ts)`); got.s != "2026-12-23" {
		t.Errorf("date(ts) = %#v, want 2026-12-23", got)
	}
	if got := evalTestExpr(t, tbl, 0, `hour("2026-12-23T14:15:00Z")`); got.i64 != 14 {
		t.Errorf("hour(str) = %#v, want 14", got)
	}

	plus := evalTestExpr(t, tbl, 0, `ts + 1h`)
	if plus.unit != table.UnitTimestamp || plus.i64 != tbl.Cols[2].I64[0]+int64(time.Hour) {
		t.Errorf("ts + 1h = %#v", plus)
	}
	minus := evalTestExpr(t, tbl, 1, `ts - 30m`)
	if minus.unit != table.UnitTimestamp || minus.i64 != tbl.Cols[2].I64[1]-int64(30*time.Minute) {
		t.Errorf("ts - 30m = %#v", minus)
	}
	diff := evalTestExpr(t, tbl, 0, `timestamp("2026-12-23T10:00:00Z") - timestamp("2026-12-23T09:00:00Z")`)
	if diff.unit != table.UnitDuration || diff.i64 != int64(time.Hour) {
		t.Errorf("ts1 - ts2 = %#v, want 1h UnitDuration", diff)
	}
}

func TestJSONAndTypeFunctions(t *testing.T) {
	tbl := makeTypedTestTable()

	if got := evalTestExpr(t, tbl, 0, `json_get(meta, "env")`); got.kind != vkStr || got.s != "prod" {
		t.Errorf("json_get(meta, env) = %#v, want prod", got)
	}
	if got := evalTestExpr(t, tbl, 0, `json_get(meta, "a.b[0].c")`); got.kind != vkI64 || got.i64 != 42 {
		t.Errorf("json_get(meta, a.b[0].c) = %#v, want 42", got)
	}
	if got := evalTestExpr(t, tbl, 2, `json_get(meta, "missing")`); got.kind != vkNull {
		t.Errorf("json_get(meta, missing) = %#v, want null", got)
	}

	if got := evalTestExpr(t, tbl, 0, `len(tags)`); got.kind != vkI64 || got.i64 != 3 {
		t.Errorf("len(json_arr) = %#v, want 3", got)
	}
	if got := evalTestExpr(t, tbl, 0, `len(meta)`); got.kind != vkI64 || got.i64 != 2 {
		t.Errorf("len(json_obj) = %#v, want 2", got)
	}
	if got := evalTestExpr(t, tbl, 0, `len("hello")`); got.kind != vkI64 || got.i64 != 5 {
		t.Errorf("len(str) = %#v, want 5", got)
	}

	if got := evalTestExpr(t, tbl, 0, `contains(tags, "x")`); got.kind != vkBool || !got.b {
		t.Errorf("contains(tags, x) row 0 = %#v, want true", got)
	}
	if got := evalTestExpr(t, tbl, 1, `contains(tags, "x")`); got.kind != vkBool || got.b {
		t.Errorf("contains(tags, x) row 1 = %#v, want false", got)
	}
	if got := evalTestExpr(t, tbl, 0, `contains("tbdsh shell", "sh")`); got.kind != vkBool || !got.b {
		t.Errorf("contains(str, substr) = %#v, want true", got)
	}

	cases := []struct {
		expr string
		row  int
		want string
	}{
		{"type(ts)", 0, "timestamp"},
		{"type(dur)", 0, "duration"},
		{"type(sz)", 0, "bytes"},
		{"type(id)", 0, "i64"},
		{"type(ratio)", 0, "f64"},
		{"type(ok)", 0, "bool"},
		{"type(tags)", 0, "list"},
		{"type(meta)", 0, "record"},
		{"type(grp)", 0, "str"},
		{"type(ratio)", 2, "null"},
	}
	for _, tc := range cases {
		got := evalTestExpr(t, tbl, tc.row, tc.expr)
		if got.kind != vkStr || got.s != tc.want {
			t.Errorf("%s (row %d) = %#v, want %q", tc.expr, tc.row, got, tc.want)
		}
	}
}

func TestRelOpsPreserveTimestampAndDurationUnits(t *testing.T) {
	tbl := makeTypedTestTable()
	sess := NewSession(Options{})

	filtered, err := sess.opWhere(tbl, `ts >= "2026-12-23T09:00:00Z"`)
	if err != nil {
		t.Fatalf("opWhere failed: %v", err)
	}
	if filtered.RowCount() != 2 {
		t.Fatalf("opWhere count = %d, want 2", filtered.RowCount())
	}
	if filtered.Cols[2].Unit != table.UnitTimestamp {
		t.Fatalf("opWhere lost UnitTimestamp")
	}

	derived, err := sess.opDerive(tbl, `next_ts = ts + 1h`)
	if err != nil {
		t.Fatalf("opDerive failed: %v", err)
	}
	ci := derived.FindCol("next_ts")
	if ci < 0 || derived.Cols[ci].Unit != table.UnitTimestamp {
		t.Fatalf("opDerive next_ts unit = %v, want UnitTimestamp", derived.Cols[ci].Unit)
	}

	agged, err := opAgg(tbl, `avg(dur) sum(dur) min(ts) max(ts) by grp`)
	if err != nil {
		t.Fatalf("opAgg failed: %v", err)
	}
	if got := agged.Cols[agged.FindCol("avg_dur")].Unit; got != table.UnitDuration {
		t.Errorf("agg avg_dur unit = %v, want UnitDuration", got)
	}
	if got := agged.Cols[agged.FindCol("sum_dur")].Unit; got != table.UnitDuration {
		t.Errorf("agg sum_dur unit = %v, want UnitDuration", got)
	}
	if got := agged.Cols[agged.FindCol("min_ts")].Unit; got != table.UnitTimestamp {
		t.Errorf("agg min_ts unit = %v, want UnitTimestamp", got)
	}
	if got := agged.Cols[agged.FindCol("max_ts")].Unit; got != table.UnitTimestamp {
		t.Errorf("agg max_ts unit = %v, want UnitTimestamp", got)
	}
	if got := agged.Cols[agged.FindCol("avg_dur")].CellDisplayString(0); got != "250ms" {
		t.Errorf("agg avg_dur display = %q, want 250ms", got)
	}

	sorted, err := opSort(tbl, []string{"ts", "desc"})
	if err != nil {
		t.Fatalf("opSort failed: %v", err)
	}
	if sorted.Cols[2].Unit != table.UnitTimestamp {
		t.Fatalf("opSort lost UnitTimestamp")
	}
	if sorted.Cols[0].I64[0] != 3 || sorted.Cols[0].I64[1] != 2 || sorted.Cols[0].I64[2] != 1 {
		t.Fatalf("opSort desc order mismatch: %v", sorted.Cols[0].I64)
	}
}
