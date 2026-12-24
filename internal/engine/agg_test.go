package engine

import (
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestOpAgg_AverageOfTimestamps_DoesNotOverflow(t *testing.T) {
	const ns = 1766480523000000000
	tbl := table.New()
	tbl.AddCol("k", table.ColStr)
	tbl.AddCol("g", table.ColStr)
	tbl.AddColWithUnit("ts", table.ColI64, table.UnitTimestamp)
	for i := 0; i < 10; i++ {
		tbl.Cols[0].PushString("a")
		tbl.Cols[1].PushString("b")
		tbl.Cols[2].PushI64(ns)
	}
	for _, query := range []string{"avg(ts)", "avg(ts) by k", "avg(ts) by k, g"} {
		out, err := opAgg(tbl, query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if got := out.Cols[len(out.Cols)-1].F64[0]; got != ns {
			t.Errorf("%s = %v, want %v", query, got, float64(ns))
		}
	}
}

func TestOpAgg_AverageOfExtremeIntegers_KeepsSign(t *testing.T) {
	tbl := table.New()
	tbl.AddCol("v", table.ColI64)
	for _, v := range []int64{-1 << 63, -1 << 63, 1<<63 - 1, -5} {
		tbl.Cols[0].PushI64(v)
	}
	out, err := opAgg(tbl, "avg(v)")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := out.Cols[0].F64[0], float64(-1<<63)/4; got != want {
		t.Errorf("avg = %v, want %v", got, want)
	}
}

func TestAggState_MergedPartials_AddFloatsInRowOrder(t *testing.T) {
	rows := [][]float64{{1e16}, {1, 1}}
	layout := &aggLayout{
		inputs:  []aggColumn{{name: "v", typ: table.ColF64}},
		metrics: []aggMetric{{spec: aggSpec{alias: "sum_v", fn: "sum", col: "v"}}},
	}
	total := newAggState(layout)
	want := 0.0
	for _, values := range rows {
		partial := newPartialAggState(layout)
		for _, v := range values {
			partial.accumulators[0][0].addFloatRange(v)
			partial.addendsInRowOrder[0].push(0, v)
			want += v
		}
		total.merge(partial)
	}
	if want == 1e16+(1+1) {
		t.Fatal("the values do not depend on the order of additions")
	}
	if got := total.table().Cols[0].F64[0]; got != want {
		t.Errorf("sum = %v, want %v", got, want)
	}
}

func TestRowKeys_TextContainingSeparatorBytes_StayDistinct(t *testing.T) {
	tbl := table.New()
	tbl.AddCol("k", table.ColStr)
	tbl.AddCol("g", table.ColStr)
	for _, row := range [][2]string{{"a\x00\x02b", "c"}, {"a", "b\x00\x02c"}} {
		tbl.Cols[0].PushString(row[0])
		tbl.Cols[1].PushString(row[1])
	}
	grouped, err := opAgg(tbl, "count() by k, g")
	if err != nil {
		t.Fatal(err)
	}
	if grouped.RowCount() != 2 {
		t.Errorf("agg returned %d groups, want 2", grouped.RowCount())
	}
	distinct, err := opDistinct(tbl, nil)
	if err != nil {
		t.Fatal(err)
	}
	if distinct.RowCount() != 2 {
		t.Errorf("distinct returned %d rows, want 2", distinct.RowCount())
	}
}

func TestRowKeys_NullAndEmptyText_StayDistinct(t *testing.T) {
	tbl := table.New()
	tbl.AddCol("k", table.ColStr)
	tbl.Cols[0].PushNull()
	tbl.Cols[0].PushString("")
	tbl.Cols[0].PushNull()
	out, err := opAgg(tbl, "count() by k")
	if err != nil {
		t.Fatal(err)
	}
	if out.RowCount() != 2 || !out.Cols[0].IsNull(0) || out.Cols[1].I64[0] != 2 || out.Cols[0].IsNull(1) {
		t.Errorf("unexpected groups: %+v", out.Cols)
	}
}
