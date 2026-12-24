package table

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestSoAAndNullBitmaps(t *testing.T) {
	tbl := New()
	tbl.AddCol("name", ColStr)
	tbl.AddColWithUnit("size", ColI64, UnitBytes)
	tbl.AddColWithUnit("dur", ColI64, UnitDuration)
	tbl.AddCol("ratio", ColF64)
	tbl.AddCol("ok", ColBool)

	if got := tbl.FindCol("size"); got != 1 {
		t.Fatalf("FindCol(size) = %d, want 1", got)
	}
	if got := tbl.FindCol("missing"); got != -1 {
		t.Fatalf("FindCol(missing) = %d, want -1", got)
	}

	tbl.Cols[0].PushString("alpha")
	tbl.Cols[1].PushI64(512)
	tbl.Cols[2].PushI64(450_000)
	tbl.Cols[3].PushF64(1.25)
	tbl.Cols[4].PushBool(true)

	tbl.Cols[0].PushNull()
	tbl.Cols[1].PushNull()
	tbl.Cols[2].PushI64(12_400_000)
	tbl.Cols[3].PushF64(3.5)
	tbl.Cols[4].PushBool(false)

	tbl.Cols[0].PushString("gamma")
	tbl.Cols[1].PushI64(8 * 1024)
	tbl.Cols[2].PushI64(1_250_000_000)
	tbl.Cols[3].PushNull()
	tbl.Cols[4].PushNull()

	if tbl.RowCount() != 3 {
		t.Fatalf("RowCount() = %d, want 3", tbl.RowCount())
	}
	if !tbl.Cols[0].HasNulls() || !tbl.Cols[1].HasNulls() || tbl.Cols[2].HasNulls() {
		t.Fatalf("unexpected HasNulls state")
	}
	if !tbl.Cols[0].IsNull(1) || tbl.Cols[0].IsNull(0) || tbl.Cols[0].IsNull(2) {
		t.Fatalf("unexpected IsNull state on col 0")
	}
	if tbl.Cols[0].StrAt(0) != "alpha" || tbl.Cols[0].StrAt(2) != "gamma" {
		t.Fatalf("unexpected StrAt values")
	}
	if tbl.Cols[1].CellRawString(0) != "512" || tbl.Cols[1].CellDisplayString(0) != "512 B" {
		t.Fatalf("unexpected size row 0: raw=%q display=%q", tbl.Cols[1].CellRawString(0), tbl.Cols[1].CellDisplayString(0))
	}
	if tbl.Cols[1].CellDisplayString(2) != "8.0 KiB" {
		t.Fatalf("unexpected size row 2 display: %q", tbl.Cols[1].CellDisplayString(2))
	}
	if tbl.Cols[2].CellDisplayString(0) != "450µs" || tbl.Cols[2].CellDisplayString(1) != "12.4ms" || tbl.Cols[2].CellDisplayString(2) != "1.25s" {
		t.Fatalf("unexpected dur displays: %q %q %q",
			tbl.Cols[2].CellDisplayString(0), tbl.Cols[2].CellDisplayString(1), tbl.Cols[2].CellDisplayString(2))
	}

	row1 := tbl.RowAt(1)
	if row1[0] != nil || row1[1] != nil || row1[2].(int64) != 12_400_000 || row1[4].(bool) != false {
		t.Fatalf("unexpected RowAt(1): %#v", row1)
	}

	cloned := tbl.CloneSchema()
	if cloned.RowCount() != 0 {
		t.Fatalf("cloned RowCount() = %d, want 0", cloned.RowCount())
	}
	if cloned.Cols[1].Unit != UnitBytes || cloned.Cols[2].Unit != UnitDuration {
		t.Fatalf("CloneSchema did not preserve Unit: %v, %v", cloned.Cols[1].Unit, cloned.Cols[2].Unit)
	}

	mat := tbl.Materialize([]int{2, 1})
	if mat.RowCount() != 2 {
		t.Fatalf("Materialize RowCount = %d, want 2", mat.RowCount())
	}
	if mat.Cols[0].StrAt(0) != "gamma" || !mat.Cols[0].IsNull(1) {
		t.Fatalf("Materialize col 0 mismatch")
	}
	if mat.Cols[1].Unit != UnitBytes || mat.Cols[1].I64[0] != 8*1024 || !mat.Cols[1].IsNull(1) {
		t.Fatalf("Materialize col 1 mismatch")
	}

	if err := cloned.AppendTable(tbl); err != nil {
		t.Fatalf("AppendTable failed: %v", err)
	}
	if err := cloned.AppendTable(mat); err != nil {
		t.Fatalf("second AppendTable failed: %v", err)
	}
	if cloned.RowCount() != 5 {
		t.Fatalf("after append RowCount = %d, want 5", cloned.RowCount())
	}
	if cloned.Cols[0].StrAt(3) != "gamma" || !cloned.Cols[0].IsNull(4) {
		t.Fatalf("after append string/null mismatch")
	}

	bad := New()
	bad.AddCol("x", ColStr)
	if err := cloned.AppendTable(bad); err == nil {
		t.Fatalf("expected error on schema mismatch")
	}
}

func TestFormatAndParseUnits(t *testing.T) {
	if got := FormatBytes(0); got != "0 B" {
		t.Fatalf("FormatBytes(0) = %q", got)
	}
	if got := FormatBytes(512); got != "512 B" {
		t.Fatalf("FormatBytes(512) = %q", got)
	}
	if got := FormatBytes(8 * 1024); got != "8.0 KiB" {
		t.Fatalf("FormatBytes(8KiB) = %q", got)
	}
	if got := FormatBytes(217 * 1024 * 1024 * 1024 / 10); got != "21.7 GiB" {
		t.Fatalf("FormatBytes(21.7GiB) = %q", got)
	}
	if got := FormatBytes(-2048); got != "-2.0 KiB" {
		t.Fatalf("FormatBytes(-2048) = %q", got)
	}
	if got := FormatBytes(math.MinInt64); !strings.HasPrefix(got, "-") {
		t.Fatalf("FormatBytes(MinInt64) = %q", got)
	}

	casesBytes := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"100B", 100, true},
		{"1k", 1024, true},
		{"1KiB", 1024, true},
		{"1KB", 1000, true},
		{"1.5GiB", int64(1.5 * 1024 * 1024 * 1024), true},
		{"100MiB", 100 * 1024 * 1024, true},
		{"500MB", 500_000_000, true},
		{"2tb", 2_000_000_000_000, true},
		{"2TiB", 2 * 1024 * 1024 * 1024 * 1024, true},
		{"bad", 0, false},
		{"", 0, false},
		{"10XB", 0, false},
	}
	for _, tc := range casesBytes {
		got, ok := ParseByteSize(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseByteSize(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	if got := FormatDuration(500); got != "500ns" {
		t.Fatalf("FormatDuration(500) = %q", got)
	}
	if got := FormatDuration(450_000); got != "450µs" {
		t.Fatalf("FormatDuration(450µs) = %q", got)
	}
	if got := FormatDuration(12_400_000); got != "12.4ms" {
		t.Fatalf("FormatDuration(12.4ms) = %q", got)
	}
	if got := FormatDuration(1_250_000_000); got != "1.25s" {
		t.Fatalf("FormatDuration(1.25s) = %q", got)
	}
	if got := FormatDuration(-1_500_000); got != "-1.5ms" {
		t.Fatalf("FormatDuration(-1.5ms) = %q", got)
	}

	casesDur := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"42ns", 42, true},
		{"10us", 10_000, true},
		{"10µs", 10_000, true},
		{"500ms", 500_000_000, true},
		{"1.5s", 1_500_000_000, true},
		{"2m", 120_000_000_000, true},
		{"1h", 3_600_000_000_000, true},
		{"1d", 86_400_000_000_000, true},
		{"2d", 172_800_000_000_000, true},
		{"0.5d", 43_200_000_000_000, true},
		{"-1d", -86_400_000_000_000, true},
		{"oops", 0, false},
	}
	for _, tc := range casesDur {
		got, ok := ParseDuration(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseDuration(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPrintFormatted(t *testing.T) {
	tbl := New()
	tbl.AddCol("name", ColStr)
	tbl.AddColWithUnit("size", ColI64, UnitBytes)
	tbl.AddCol("ok", ColBool)

	tbl.Cols[0].PushString("a,b")
	tbl.Cols[1].PushI64(2048)
	tbl.Cols[2].PushBool(true)

	tbl.Cols[0].PushNull()
	tbl.Cols[1].PushNull()
	tbl.Cols[2].PushBool(false)

	var buf bytes.Buffer
	if err := tbl.PrintFormatted(&buf, 0, "table", false, false); err != nil {
		t.Fatalf("table format failed: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "2.0 KiB") || !strings.Contains(out, "null") {
		t.Fatalf("unexpected table output:\n%s", out)
	}

	buf.Reset()
	if err := tbl.PrintFormatted(&buf, 0, "table", false, true); err != nil {
		t.Fatalf("raw table format failed: %v", err)
	}
	if !strings.Contains(buf.String(), "2048") {
		t.Fatalf("expected raw number in table output:\n%s", buf.String())
	}

	buf.Reset()
	if err := tbl.PrintFormatted(&buf, 0, "json", false, false); err != nil {
		t.Fatalf("json format failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 NDJSON lines, got %d: %s", len(lines), buf.String())
	}
	var obj0, obj1 map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &obj0); err != nil {
		t.Fatalf("invalid JSON line 0: %v", err)
	}
	if obj0["size"].(float64) != 2048 || obj0["ok"].(bool) != true {
		t.Fatalf("unexpected obj0: %#v", obj0)
	}
	if err := json.Unmarshal([]byte(lines[1]), &obj1); err != nil {
		t.Fatalf("invalid JSON line 1: %v", err)
	}
	if obj1["name"] != nil || obj1["size"] != nil {
		t.Fatalf("expected real JSON null in obj1: %#v", obj1)
	}

	buf.Reset()
	if err := tbl.PrintFormatted(&buf, 0, "csv", false, false); err != nil {
		t.Fatalf("csv format failed: %v", err)
	}
	csvOut := buf.String()
	if !strings.Contains(csvOut, `"a,b",2048,true`) {
		t.Fatalf("unexpected csv output:\n%s", csvOut)
	}

	buf.Reset()
	if err := tbl.PrintFormatted(&buf, 0, "tsv", false, false); err != nil {
		t.Fatalf("tsv format failed: %v", err)
	}
	if !strings.Contains(buf.String(), "a,b\t2048\ttrue") {
		t.Fatalf("unexpected tsv output:\n%s", buf.String())
	}

	buf.Reset()
	if err := tbl.PrintFormatted(&buf, 0, "md", false, false); err != nil {
		t.Fatalf("md format failed: %v", err)
	}
	if !strings.Contains(buf.String(), "---:") || !strings.Contains(buf.String(), "2.0 KiB") {
		t.Fatalf("unexpected md output:\n%s", buf.String())
	}

	buf.Reset()
	if err := tbl.PrintFormatted(&buf, 1, "table", false, false); err != nil {
		t.Fatalf("truncated table failed: %v", err)
	}
	if !strings.Contains(buf.String(), "showing 1 of 2 rows") {
		t.Fatalf("expected truncation notice:\n%s", buf.String())
	}
}

func TestBinaryRoundTrip(t *testing.T) {
	tbl := New()
	tbl.AddCol("name", ColStr)
	tbl.AddColWithUnit("bytes", ColI64, UnitBytes)
	tbl.AddColWithUnit("lat", ColI64, UnitDuration)
	tbl.AddCol("score", ColF64)
	tbl.AddCol("active", ColBool)

	tbl.Cols[0].PushString("one")
	tbl.Cols[1].PushI64(4096)
	tbl.Cols[2].PushI64(5_000_000)
	tbl.Cols[3].PushF64(3.14159)
	tbl.Cols[4].PushBool(true)

	tbl.Cols[0].PushNull()
	tbl.Cols[1].PushNull()
	tbl.Cols[2].PushI64(123)
	tbl.Cols[3].PushNull()
	tbl.Cols[4].PushBool(false)

	data := tbl.EncodeBinary()
	decoded, err := DecodeBinary(data)
	if err != nil {
		t.Fatalf("DecodeBinary failed: %v", err)
	}
	if len(decoded.Cols) != len(tbl.Cols) || decoded.RowCount() != tbl.RowCount() {
		t.Fatalf("decoded shape mismatch")
	}
	if decoded.Cols[1].Unit != UnitBytes || decoded.Cols[2].Unit != UnitDuration {
		t.Fatalf("decoded Unit mismatch: %v, %v", decoded.Cols[1].Unit, decoded.Cols[2].Unit)
	}
	if decoded.Cols[0].StrAt(0) != "one" || !decoded.Cols[0].IsNull(1) {
		t.Fatalf("decoded str/null mismatch")
	}
	if decoded.Cols[1].I64[0] != 4096 || !decoded.Cols[1].IsNull(1) {
		t.Fatalf("decoded i64/null mismatch")
	}
	if decoded.Cols[3].F64[0] != 3.14159 || !decoded.Cols[3].IsNull(1) {
		t.Fatalf("decoded f64/null mismatch")
	}
	if !decoded.Cols[4].Bool[0] || decoded.Cols[4].Bool[1] {
		t.Fatalf("decoded bool mismatch")
	}

	if _, err := DecodeBinary([]byte("bad")); err == nil {
		t.Fatalf("expected error on truncated binary")
	}
}

func TestManyNullsGeometricGrowth(t *testing.T) {
	const n = 50000
	tbl := New()
	tbl.AddCol("id", ColI64)
	tbl.AddCol("name", ColStr)

	for i := 0; i < n; i++ {
		tbl.Cols[0].PushNull()
		tbl.Cols[1].PushNull()
	}
	tbl.Cols[0].PushI64(42)
	tbl.Cols[1].PushString("end")

	total := n + 1
	if tbl.RowCount() != total {
		t.Fatalf("RowCount() = %d, want %d", tbl.RowCount(), total)
	}
	for i := 0; i < n; i++ {
		if !tbl.Cols[0].IsNull(i) || !tbl.Cols[1].IsNull(i) {
			t.Fatalf("expected row %d to be NULL", i)
		}
	}
	if tbl.Cols[0].IsNull(n) || tbl.Cols[0].I64[n] != 42 {
		t.Fatalf("expected row %d col 0 = 42, got null=%v val=%d", n, tbl.Cols[0].IsNull(n), tbl.Cols[0].I64[n])
	}
	if tbl.Cols[1].IsNull(n) || tbl.Cols[1].StrAt(n) != "end" {
		t.Fatalf("expected row %d col 1 = %q, got null=%v val=%q", n, "end", tbl.Cols[1].IsNull(n), tbl.Cols[1].StrAt(n))
	}

	indices := []int{0, 12345, n - 1, n}
	mat := tbl.Materialize(indices)
	if mat.RowCount() != len(indices) {
		t.Fatalf("Materialize RowCount = %d, want %d", mat.RowCount(), len(indices))
	}
	if !mat.Cols[0].IsNull(0) || !mat.Cols[0].IsNull(1) || !mat.Cols[0].IsNull(2) || mat.Cols[0].IsNull(3) || mat.Cols[0].I64[3] != 42 {
		t.Fatalf("Materialize col 0 mismatch")
	}
	if !mat.Cols[1].IsNull(0) || !mat.Cols[1].IsNull(1) || !mat.Cols[1].IsNull(2) || mat.Cols[1].IsNull(3) || mat.Cols[1].StrAt(3) != "end" {
		t.Fatalf("Materialize col 1 mismatch")
	}

	dst := tbl.CloneSchema()
	if err := dst.AppendTable(tbl); err != nil {
		t.Fatalf("first AppendTable failed: %v", err)
	}
	if err := dst.AppendTable(mat); err != nil {
		t.Fatalf("second AppendTable failed: %v", err)
	}
	if dst.RowCount() != total+len(indices) {
		t.Fatalf("AppendTable RowCount = %d, want %d", dst.RowCount(), total+len(indices))
	}
	if !dst.Cols[0].IsNull(0) || !dst.Cols[0].IsNull(n-1) || dst.Cols[0].IsNull(n) || dst.Cols[0].I64[n] != 42 {
		t.Fatalf("AppendTable first segment mismatch")
	}
	if !dst.Cols[0].IsNull(total) || !dst.Cols[0].IsNull(total+2) || dst.Cols[0].IsNull(total+3) || dst.Cols[0].I64[total+3] != 42 {
		t.Fatalf("AppendTable second segment mismatch")
	}

	encoded := tbl.EncodeBinary()
	decoded, err := DecodeBinary(encoded)
	if err != nil {
		t.Fatalf("DecodeBinary failed: %v", err)
	}
	if decoded.RowCount() != total {
		t.Fatalf("decoded RowCount = %d, want %d", decoded.RowCount(), total)
	}
	wantNullBytes := (total + 7) >> 3
	if len(decoded.Cols[0].Nulls) != wantNullBytes {
		t.Fatalf("decoded col 0 Nulls len = %d, want %d", len(decoded.Cols[0].Nulls), wantNullBytes)
	}
	for i := 0; i < n; i++ {
		if !decoded.Cols[0].IsNull(i) || !decoded.Cols[1].IsNull(i) {
			t.Fatalf("decoded expected row %d to be NULL", i)
		}
	}
	if decoded.Cols[0].IsNull(n) || decoded.Cols[0].I64[n] != 42 {
		t.Fatalf("decoded row %d col 0 mismatch", n)
	}
	if decoded.Cols[1].IsNull(n) || decoded.Cols[1].StrAt(n) != "end" {
		t.Fatalf("decoded row %d col 1 mismatch", n)
	}
}

func TestTimestampUnitAndCompoundDuration(t *testing.T) {
	if UnitTimestamp.String() != "timestamp" {
		t.Fatalf("UnitTimestamp.String() = %q, want %q", UnitTimestamp.String(), "timestamp")
	}

	casesTS := []struct {
		in   string
		want string
		ok   bool
	}{
		{"2026-12-23T09:00:00Z", "2026-12-23T09:00:00Z", true},
		{"2026-12-23T09:00:00.123456Z", "2026-12-23T09:00:00.123456Z", true},
		{"2026-12-23 09:30:15", "2026-12-23T09:30:15Z", true},
		{"2026-12-23", "2026-12-23T00:00:00Z", true},
		{"not-a-timestamp", "", false},
		{"", "", false},
	}
	for _, tc := range casesTS {
		ns, ok := ParseTimestamp(tc.in)
		if ok != tc.ok {
			t.Errorf("ParseTimestamp(%q) ok = %v, want %v", tc.in, ok, tc.ok)
			continue
		}
		if ok {
			if got := FormatTimestamp(ns); got != tc.want {
				t.Errorf("FormatTimestamp(ParseTimestamp(%q)) = %q, want %q", tc.in, got, tc.want)
			}
		}
	}

	tbl := New()
	tbl.AddColWithUnit("ts", ColI64, UnitTimestamp)
	ns0, _ := ParseTimestamp("2026-12-23T09:00:00Z")
	ns1, _ := ParseTimestamp("2026-12-23T09:00:00.5Z")
	tbl.Cols[0].PushI64(ns0)
	tbl.Cols[0].PushI64(ns1)
	tbl.Cols[0].PushNull()

	if got := tbl.Cols[0].CellDisplayString(0); got != "2026-12-23T09:00:00Z" {
		t.Errorf("CellDisplayString(0) = %q", got)
	}
	if got := tbl.Cols[0].CellRawString(0); got != "2026-12-23T09:00:00Z" {
		t.Errorf("CellRawString(0) = %q", got)
	}
	if got := tbl.Cols[0].CellDisplayString(1); got != "2026-12-23T09:00:00.5Z" {
		t.Errorf("CellDisplayString(1) = %q", got)
	}
	if got := tbl.Cols[0].CellRawString(2); got != "" {
		t.Errorf("CellRawString(2) = %q, want empty", got)
	}

	dec, err := DecodeBinary(tbl.EncodeBinary())
	if err != nil {
		t.Fatalf("DecodeBinary failed: %v", err)
	}
	if dec.Cols[0].Unit != UnitTimestamp || dec.Cols[0].I64[0] != ns0 {
		t.Fatalf("DecodeBinary did not preserve UnitTimestamp")
	}

	casesDur := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"1m30s", 90_000_000_000, true},
		{"2h15m", 8_100_000_000_000, true},
		{"-1m30s", -90_000_000_000, true},
		{"2.5s", 2_500_000_000, true},
		{"150ms", 150_000_000, true},
	}
	for _, tc := range casesDur {
		got, ok := ParseDuration(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseDuration(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
