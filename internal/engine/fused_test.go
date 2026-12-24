package engine

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

func newFusedTestSession(t *testing.T, dir string) *Session {
	t.Helper()
	var stdout, stderr bytes.Buffer
	s := NewSession(Options{
		Stdin:  bytes.NewReader(nil),
		Stdout: &stdout,
		Stderr: &stderr,
		Format: "table",
	})
	s.mu.Lock()
	s.cwd = dir
	s.env["PWD"] = dir
	s.mu.Unlock()
	return s
}

func canonicalRows(tbl *table.Table) ([]string, [][]string) {
	cols := make([]string, len(tbl.Cols))
	for i := range tbl.Cols {
		cols[i] = tbl.Cols[i].Name
	}
	n := tbl.RowCount()
	rows := make([][]string, n)
	for r := 0; r < n; r++ {
		row := make([]string, len(tbl.Cols))
		for ci := range tbl.Cols {
			c := &tbl.Cols[ci]
			if c.IsNull(r) {
				row[ci] = "<NULL>"
			} else if c.Type == table.ColF64 {
				row[ci] = fmt.Sprintf("%.6f", c.F64[r])
			} else {
				row[ci] = c.CellRawString(r)
			}
		}
		rows[r] = row
	}
	sort.Slice(rows, func(i, j int) bool {
		for c := range rows[i] {
			if rows[i][c] != rows[j][c] {
				return rows[i][c] < rows[j][c]
			}
		}
		return false
	})
	return cols, rows
}

func assertTablesEqualUnordered(t *testing.T, label string, got, want *table.Table) {
	t.Helper()
	if got == nil || want == nil {
		t.Fatalf("%s: nil table (got=%v want=%v)", label, got, want)
	}
	gotCols, gotRows := canonicalRows(got)
	wantCols, wantRows := canonicalRows(want)
	if len(gotCols) != len(wantCols) {
		t.Fatalf("%s: col count mismatch got=%v want=%v", label, gotCols, wantCols)
	}
	for i := range gotCols {
		if gotCols[i] != wantCols[i] {
			t.Fatalf("%s: col[%d] name mismatch got=%q want=%q", label, i, gotCols[i], wantCols[i])
		}
		if got.Cols[i].Type != want.Cols[i].Type {
			t.Fatalf("%s: col[%d] (%s) type mismatch got=%s want=%s",
				label, i, gotCols[i], got.Cols[i].Type, want.Cols[i].Type)
		}
	}
	if len(gotRows) != len(wantRows) {
		t.Fatalf("%s: row count mismatch got=%d want=%d\ngot=%v\nwant=%v",
			label, len(gotRows), len(wantRows), gotRows, wantRows)
	}
	for r := range gotRows {
		for c := range gotRows[r] {
			if gotRows[r][c] != wantRows[r][c] {
				t.Fatalf("%s: row[%d] col[%d] (%s) mismatch got=%q want=%q\ngotRow=%v\nwantRow=%v",
					label, r, c, gotCols[c], gotRows[r][c], wantRows[r][c], gotRows[r], wantRows[r])
			}
		}
	}
}

func evalNonFused(t *testing.T, s *Session, path string, rest string) *table.Table {
	t.Helper()
	ctx := context.Background()
	tbl, err := s.openFileAsTable(path)
	if err != nil {
		t.Fatalf("openFileAsTable(%s): %v", path, err)
	}
	s.mu.Lock()
	s.tableVars["__ref"] = tbl
	s.mu.Unlock()
	src := "$__ref"
	if rest != "" {
		src += " | " + rest
	}
	got, code, err := s.EvalString(ctx, src)
	if err != nil || code != 0 {
		t.Fatalf("non-fused %q failed: code=%d err=%v", src, code, err)
	}
	return got
}

func TestFusedCSVEquivalence(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "events.csv")
	var b bytes.Buffer
	b.WriteString("region,service,status,bytes,latency_ms,ok,msg\n")
	b.WriteString("us-east,api,500,600000,120.5,false,timeout error\n")
	b.WriteString("us-east,api,200,1024,10.2,true,ok\n")
	b.WriteString("us-east,auth,502,700000,250.0,false,bad gateway\n")
	b.WriteString("eu-west,api,500,520000,90.5,false,\n")
	b.WriteString("eu-west,api,503,,300.0,false,overloaded\n")
	b.WriteString("ap-south,billing,404,400000,45.0,false,not found\n")
	b.WriteString("ap-south,api,500,900000,150.25,false,server crash\n")
	b.WriteString(",api,500,600000,50.0,false,missing region\n")
	if err := os.WriteFile(csvPath, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newFusedTestSession(t, dir)
	ctx := context.Background()

	cases := []struct {
		name string
		rest string
	}{
		{"filter+agg_single_by", `where status >= 500 | agg n=count(), total=sum(bytes), avg_b=avg(bytes), min_b=min(bytes), max_b=max(bytes) by service`},
		{"filter_unit_bytes", `where bytes > 500KiB and service == "api" | agg count(), sum(bytes), avg(latency_ms) by region`},
		{"filter_or_not", `where (status == 500 or status == 503) and not (service == "auth") | agg count(), sum(bytes) by region, service`},
		{"filter_string_ops", `where msg contains "error" or msg startswith "bad" or msg endswith "crash" | agg count(), sum(bytes) by service`},
		{"filter_is_null", `where msg is null | agg count(), sum(bytes) by region`},
		{"filter_is_not_null", `where bytes is not null and msg is not null | agg count(), count(bytes), sum(bytes) by service`},
		{"filter_bool", `where ok == false and status >= 500 | agg count(), min(bytes), max(bytes) by region`},
		{"global_agg", `where status >= 500 | agg count(), sum(bytes), avg(latency_ms), min(bytes), max(bytes)`},
		{"agg_only_no_where", `agg count(), sum(bytes), avg(latency_ms) by region`},
		{"empty_result_with_by", `where status == 999 | agg count(), sum(bytes) by service`},
		{"empty_result_global", `where status == 999 | agg count(), sum(bytes)`},
		{"p95_fallback", `where status >= 500 | agg count(), p95(latency_ms) by service`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			query := "open " + csvPath + " | " + tc.rest
			got, code, err := s.EvalString(ctx, query)
			if err != nil || code != 0 {
				t.Fatalf("fused %q failed: code=%d err=%v", query, code, err)
			}
			want := evalNonFused(t, s, csvPath, tc.rest)
			assertTablesEqualUnordered(t, tc.name, got, want)
		})
	}
}

func TestFusedCSVWhereOnly(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "w.csv")
	data := "id,service,status,bytes\n1,api,500,100\n2,web,200,200\n3,api,503,300\n"
	if err := os.WriteFile(csvPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()

	query := "open " + csvPath + ` | where status >= 500`
	got, code, err := s.EvalString(ctx, query)
	if err != nil || code != 0 {
		t.Fatalf("fused where failed: code=%d err=%v", code, err)
	}
	want := evalNonFused(t, s, csvPath, `where status >= 500`)
	assertTablesEqualUnordered(t, "where_only", got, want)
}

func TestFusedCSVQuotedFallback(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "quoted.csv")
	data := "service,status,bytes,msg\napi,500,100,\"hello, world\"\nweb,500,250,\"quoted \"\"msg\"\"\"\n"
	if err := os.WriteFile(csvPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()

	rest := `where status >= 500 | agg count(), sum(bytes) by service`
	got, code, err := s.EvalString(ctx, "open "+csvPath+" | "+rest)
	if err != nil || code != 0 {
		t.Fatalf("quoted fallback failed: code=%d err=%v", code, err)
	}
	want := evalNonFused(t, s, csvPath, rest)
	assertTablesEqualUnordered(t, "quoted_csv", got, want)
}

func TestFusedTSVEquivalence(t *testing.T) {
	dir := t.TempDir()
	tsvPath := filepath.Join(dir, "events.tsv")
	data := "region\tservice\tstatus\tbytes\n" +
		"us-east\tapi\t500\t1200\n" +
		"us-east\tweb\t200\t500\n" +
		"eu-west\tapi\t502\t800\n" +
		"eu-west\tapi\t500\t400\n"
	if err := os.WriteFile(tsvPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()

	rest := `where status >= 500 | agg count(), sum(bytes), avg(bytes), min(bytes), max(bytes) by region, service`
	got, code, err := s.EvalString(ctx, "open "+tsvPath+" | "+rest)
	if err != nil || code != 0 {
		t.Fatalf("tsv failed: code=%d err=%v", code, err)
	}
	want := evalNonFused(t, s, tsvPath, rest)
	assertTablesEqualUnordered(t, "tsv", got, want)
}

func TestFusedNDJSONEquivalence(t *testing.T) {
	dir := t.TempDir()
	ndPath := filepath.Join(dir, "logs.ndjson")
	lines := []string{
		`{"ts":1,"service":"api","region":"us-east","status":500,"bytes":600000,"latency":12.5,"ok":false,"meta":{"k":"v"}}`,
		`{"ts":2,"service":"api","region":"us-east","status":200,"bytes":1000,"latency":1.2,"ok":true,"tags":["a","b"]}`,
		`{"ts":3,"service":"auth","region":"eu-west","status":502,"bytes":700000,"latency":45.0,"ok":false}`,
		`{"ts":4,"service":"api","region":"eu-west","status":500,"bytes":null,"latency":22.0,"ok":false}`,
		`{"ts":5,"service":"api","region":"us-east","status":503,"bytes":800000,"latency":30.5,"ok":false}`,
		`{"ts":6,"service":"billing","region":"ap-south","status":500,"bytes":500000,"latency":18.0,"ok":false}`,
	}
	var b bytes.Buffer
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(ndPath, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()

	cases := []struct {
		name string
		rest string
	}{
		{"ndjson_by_service", `where status >= 500 | agg count(), sum(bytes), avg(latency), min(bytes), max(bytes) by service`},
		{"ndjson_multi_by", `where ok == false | agg count(), sum(bytes) by region, service`},
		{"ndjson_unit_bytes", `where bytes > 500KiB and status >= 500 | agg count(), sum(bytes) by service`},
		{"ndjson_is_null", `where bytes is null | agg count() by service`},
		{"ndjson_global", `where status >= 500 | agg count(), sum(bytes), avg(latency)`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, code, err := s.EvalString(ctx, "open "+ndPath+" | "+tc.rest)
			if err != nil || code != 0 {
				t.Fatalf("ndjson fused failed: code=%d err=%v", code, err)
			}
			want := evalNonFused(t, s, ndPath, tc.rest)
			assertTablesEqualUnordered(t, tc.name, got, want)
		})
	}
}

func TestFusedNDJSONUnicodeEscapeFallback(t *testing.T) {
	dir := t.TempDir()
	ndPath := filepath.Join(dir, "esc.ndjson")
	data := "{\"service\":\"api\\u002d1\",\"status\":500,\"bytes\":100}\n{\"service\":\"api-1\",\"status\":500,\"bytes\":200}\n"
	if err := os.WriteFile(ndPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()
	rest := `where status >= 500 | agg count(), sum(bytes) by service`
	got, code, err := s.EvalString(ctx, "open "+ndPath+" | "+rest)
	if err != nil || code != 0 {
		t.Fatalf("unicode escape fallback failed: code=%d err=%v", code, err)
	}
	want := evalNonFused(t, s, ndPath, rest)
	assertTablesEqualUnordered(t, "unicode_escape", got, want)
}

func TestFusedNDJSONDuplicateKeys(t *testing.T) {
	dir := t.TempDir()
	ndPath := filepath.Join(dir, "dup.ndjson")
	data := "{\"a\":1,\"a\":2,\"b\":3}\n{\"a\":null,\"a\":null,\"b\":5}\n"
	if err := os.WriteFile(ndPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()

	rest := `agg count(), sum(a), sum(b), min(b), max(b)`
	got, code, err := s.EvalString(ctx, "open "+ndPath+" | "+rest)
	if err != nil || code != 0 {
		t.Fatalf("duplicate keys fused failed: code=%d err=%v", code, err)
	}
	want := evalNonFused(t, s, ndPath, rest)
	assertTablesEqualUnordered(t, "duplicate_keys", got, want)
	if got.Cols[2].IsNull(0) || got.Cols[2].I64[0] != 8 {
		t.Fatalf("expected sum(b)=8 (not NULL or partial), got col=%+v", got.Cols[2])
	}
}

func TestFusedInt64Precision(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "big.csv")
	data := "grp,val\na,9007199254740992\na,1\na,2\n"
	if err := os.WriteFile(csvPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()
	got, code, err := s.EvalString(ctx, "open "+csvPath+" | agg sum(val), max(val) by grp")
	if err != nil || code != 0 {
		t.Fatalf("big int64 failed: code=%d err=%v", code, err)
	}
	if got.Cols[1].Type != table.ColI64 {
		t.Fatalf("expected ColI64 for sum(val), got %s", got.Cols[1].Type)
	}
	wantSum := int64(9007199254740995)
	if got.Cols[1].I64[0] != wantSum {
		t.Fatalf("int64 precision lost: got %d want %d", got.Cols[1].I64[0], wantSum)
	}
	if got.Cols[2].I64[0] != 9007199254740992 {
		t.Fatalf("max mismatch: got %d", got.Cols[2].I64[0])
	}
}

func TestParseNumbersHelpers(t *testing.T) {
	ints := []string{"0", "42", "-12345", "9007199254740993", "-9223372036854775808"}
	for _, s := range ints {
		if _, ok := formats.ParseInt64([]byte(s)); !ok {
			t.Errorf("formats.ParseInt64(%q) failed", s)
		}
	}
	floats := []struct {
		in   string
		want float64
	}{
		{"0.5", 0.5},
		{"-12.345", -12.345},
		{"1e5", 1e5},
		{"1234567890.12345", 1234567890.12345},
	}
	for _, tc := range floats {
		got, ok := formats.ParseFloat64([]byte(tc.in))
		if !ok || math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("formats.ParseFloat64(%q) = (%v, %v), want %v", tc.in, got, ok, tc.want)
		}
	}
}

func TestFusedNDJSONWhereOnly(t *testing.T) {
	dir := t.TempDir()
	ndPath := filepath.Join(dir, "where.ndjson")
	lines := []string{
		`{"ts":1,"service":"api","status":500,"bytes":600000,"ok":false}`,
		`{"ts":2,"service":"web","status":200,"bytes":1000,"ok":true}`,
		`{"ts":3,"service":"api","status":503,"bytes":750000,"ok":false}`,
		`{"ts":4,"service":"auth","status":404,"bytes":200,"ok":false}`,
	}
	var b bytes.Buffer
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(ndPath, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newFusedTestSession(t, dir)
	ctx := context.Background()

	rest := `where status >= 500 and ok == false`
	got, code, err := s.EvalString(ctx, "open "+ndPath+" | "+rest)
	if err != nil || code != 0 {
		t.Fatalf("ndjson where-only failed: code=%d err=%v", code, err)
	}
	want := evalNonFused(t, s, ndPath, rest)
	sortCols := func(tbl *table.Table) {
		sort.Slice(tbl.Cols, func(i, j int) bool { return tbl.Cols[i].Name < tbl.Cols[j].Name })
	}
	sortCols(got)
	sortCols(want)
	assertTablesEqualUnordered(t, "ndjson_where_only", got, want)
}

func TestParallelCSVParsingAndPromotion(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("id,grp,val_i64,val_promote_f64,val_promote_str,flag\n")
	const nRows = 3000
	for i := 0; i < nRows; i++ {
		grp := fmt.Sprintf("svc-%d", i%7)
		fval := fmt.Sprintf("%d", i)
		sval := fmt.Sprintf("%d", i*2)
		if i == 1500 {
			fval = "12.5"
			sval = "oops"
		}
		if i == 2500 {
			fmt.Fprintf(&b, "%d,%s,,%s,%s,true\n", i, grp, fval, sval)
			continue
		}
		flag := "true"
		if i%2 == 1 {
			flag = "false"
		}
		fmt.Fprintf(&b, "%d,%s,%d,%s,%s,%s\n", i, grp, i*10, fval, sval, flag)
	}

	raw := b.Bytes()
	if len(raw) < formats.ParallelCSVThreshold {
		t.Fatalf("test CSV too small (%d bytes) to exercise parallel path", len(raw))
	}
	tbl, err := formats.ParseDelimited(bytes.NewReader(raw), ',')
	if err != nil {
		t.Fatal(err)
	}
	if tbl.RowCount() != nRows {
		t.Fatalf("row count mismatch: got %d want %d", tbl.RowCount(), nRows)
	}
	if tbl.Cols[0].Type != table.ColI64 {
		t.Fatalf("id col expected ColI64, got %s", tbl.Cols[0].Type)
	}
	if tbl.Cols[1].Type != table.ColStr {
		t.Fatalf("grp col expected ColStr, got %s", tbl.Cols[1].Type)
	}
	if tbl.Cols[2].Type != table.ColI64 {
		t.Fatalf("val_i64 col expected ColI64, got %s", tbl.Cols[2].Type)
	}
	if !tbl.Cols[2].IsNull(2500) {
		t.Fatalf("expected row 2500 val_i64 to be NULL")
	}
	if tbl.Cols[3].Type != table.ColF64 {
		t.Fatalf("val_promote_f64 col expected ColF64, got %s", tbl.Cols[3].Type)
	}
	if math.Abs(tbl.Cols[3].F64[1500]-12.5) > 1e-9 {
		t.Fatalf("row 1500 val_promote_f64 got %v want 12.5", tbl.Cols[3].F64[1500])
	}
	if tbl.Cols[4].Type != table.ColStr {
		t.Fatalf("val_promote_str col expected ColStr, got %s", tbl.Cols[4].Type)
	}
	if tbl.Cols[4].StrAt(1500) != "oops" || tbl.Cols[4].StrAt(0) != "0" {
		t.Fatalf("val_promote_str mismatch: row0=%q row1500=%q", tbl.Cols[4].StrAt(0), tbl.Cols[4].StrAt(1500))
	}
	if tbl.Cols[5].Type != table.ColBool {
		t.Fatalf("flag col expected ColBool, got %s", tbl.Cols[5].Type)
	}

	res, err := opAgg(tbl, "count(), count(val_i64), sum(val_i64), avg(val_promote_f64), min(val_i64), max(val_i64) by grp")
	if err != nil {
		t.Fatalf("opAgg str fast path failed: %v", err)
	}
	if res.RowCount() != 7 {
		t.Fatalf("expected 7 groups, got %d", res.RowCount())
	}

	resI64, err := opAgg(tbl, "count(), sum(val_i64) by id")
	if err != nil {
		t.Fatalf("opAgg i64 fast path failed: %v", err)
	}
	if resI64.RowCount() != nRows {
		t.Fatalf("expected %d i64 groups, got %d", nRows, resI64.RowCount())
	}
}
