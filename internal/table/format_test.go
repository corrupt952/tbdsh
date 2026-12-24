package table

import (
	"encoding/csv"
	"math"
	"reflect"
	"strings"
	"testing"
)

func render(t *testing.T, tbl *Table, format string) string {
	t.Helper()
	var b strings.Builder
	if err := tbl.PrintFormatted(&b, 0, format, false, false); err != nil {
		t.Fatalf("PrintFormatted(%s): %v", format, err)
	}
	return b.String()
}

func stringTable(names []string, rows ...[]string) *Table {
	tbl := New()
	for _, name := range names {
		tbl.AddCol(name, ColStr)
	}
	for _, row := range rows {
		for i, v := range row {
			tbl.Cols[i].PushString(v)
		}
	}
	return tbl
}

func TestPrintCSV_SingleColumnWithEmptyValues_KeepsEveryRecord(t *testing.T) {
	tbl := stringTable([]string{"a"}, []string{""}, []string{"x"}, []string{""})
	tbl.Cols[0].PushNull()
	records, err := csv.NewReader(strings.NewReader(render(t, tbl, "csv"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"a"}, {""}, {"x"}, {""}, {""}}
	if !reflect.DeepEqual(records, want) {
		t.Errorf("records = %q, want %q", records, want)
	}
}

func TestPrintCSV_QuotesAndLineBreaks_ReadBackUnchanged(t *testing.T) {
	values := []string{`a"b`, "x,y", "two\nlines", " lead", "日本語", `\.`}
	tbl := stringTable([]string{"k,1", "v"})
	for _, v := range values {
		tbl.Cols[0].PushString(v)
		tbl.Cols[1].PushString(v)
	}
	records, err := csv.NewReader(strings.NewReader(render(t, tbl, "csv"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(records[0], []string{"k,1", "v"}) {
		t.Errorf("header = %q", records[0])
	}
	for i, v := range values {
		if records[i+1][0] != v || records[i+1][1] != v {
			t.Errorf("record %d = %q, want %q twice", i, records[i+1], v)
		}
	}
}

func TestPrintLTSV_NameThatCannotBeALabel_ReturnsError(t *testing.T) {
	for _, name := range []string{"a:b", "a\tb", "a\nb", ""} {
		tbl := stringTable([]string{name}, []string{"v"})
		var b strings.Builder
		err := tbl.PrintFormatted(&b, 0, "ltsv", false, false)
		if err == nil {
			t.Errorf("name %q: wrote %q, want an error", name, b.String())
		}
	}
}

func TestPrintTable_ControlCharacters_AreNotSentToTheTerminal(t *testing.T) {
	tbl := stringTable([]string{"a\x07"}, []string{"x\x00\x01\x08\x0b\x0c\x7f\u009b31my"})
	out := render(t, tbl, "table")
	for _, r := range out {
		if r != '\n' && (r < 0x20 || (r >= 0x7f && r < 0xa0)) {
			t.Fatalf("output %q contains control character %U", out, r)
		}
	}
	if !strings.Contains(out, "x31my") {
		t.Errorf("output %q lost the printable characters", out)
	}
}

func TestPrintTable_WideCharacters_ColumnsStayAligned(t *testing.T) {
	cases := []struct {
		value string
		width int
	}{
		{"✅", 2}, {"❌", 2}, {"⭐", 2}, {"⚡", 2}, {"🀄", 2}, {"漢", 2}, {"ａ", 2},
		{"é", 1}, {"e\u0301", 1}, {"→", 1}, {"🌡", 1}, {"ｱ", 1},
	}
	for _, tc := range cases {
		tbl := stringTable([]string{"abcd", "z"}, []string{tc.value, "z"})
		got := strings.Split(render(t, tbl, "table"), "\n")[2]
		want := tc.value + strings.Repeat(" ", 4-tc.width) + "  z"
		if got != want {
			t.Errorf("%q (%U): row %q, want %q", tc.value, []rune(tc.value)[0], got, want)
		}
	}
}

func TestPrintTable_EscapeSequencesAndLineBreaks_AreReplaced(t *testing.T) {
	cases := map[string]string{
		"\x1b[1;31mred\x1b[0m":       "red",
		"\x1b]8;;http://x\x07link":   "link",
		"\x1b]0;title\x1b\\after":    "after",
		"a\r\nb\nc\rd\te":            "a↵b↵c↵d e",
		"trailing\x1b":               "trailing",
		"cut\x1b[12":                 "cut",
		"unterminated\x1b]0;title":   "unterminated",
		"bad utf-8 \xff stays\x07 !": "bad utf-8 \xff stays !",
	}
	for value, want := range cases {
		out := render(t, stringTable([]string{"v"}, []string{value}), "table")
		if got := strings.TrimRight(strings.Split(out, "\n")[2], " "); got != want {
			t.Errorf("%q: row = %q, want %q", value, got, want)
		}
	}
}

func TestPrintJSON_NonFiniteNumbersAndNulls_AreNull(t *testing.T) {
	tbl := New()
	col := tbl.AddCol(`f"`, ColF64)
	col.PushF64(math.NaN())
	col.PushF64(math.Inf(-1))
	col.PushNull()
	col.PushF64(-0.5)
	want := strings.Repeat("{\"f\\\"\":null}\n", 3) + "{\"f\\\"\":-0.5}\n"
	if got := render(t, tbl, "json"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPrintTSVAndLTSV_TabsAndLineBreaks_StayOnOneLine(t *testing.T) {
	tbl := stringTable([]string{"a", "b"}, []string{"x\ty", "1\r\n2"})
	if got, want := render(t, tbl, "tsv"), "a\tb\nx\\ty\t1\\r\\n2\n"; got != want {
		t.Errorf("tsv = %q, want %q", got, want)
	}
	if got, want := render(t, tbl, "ltsv"), "a:x\\ty\tb:1\\r\\n2\n"; got != want {
		t.Errorf("ltsv = %q, want %q", got, want)
	}
}

func TestPrintFormatted_LargeTableParallelPath_PreservesOrderAndEscaping(t *testing.T) {
	const rows = parallelFormatThreshold + 50
	tbl := New()
	tbl.AddCol("id", ColI64)
	tbl.AddCol("val", ColF64)
	tbl.AddCol("txt", ColStr)
	for r := 0; r < rows; r++ {
		tbl.Cols[0].PushI64(int64(r))
		if r%10 == 0 {
			tbl.Cols[1].PushNull()
			tbl.Cols[2].PushString("a,b\"c")
		} else {
			tbl.Cols[1].PushF64(float64(r) + 0.5)
			tbl.Cols[2].PushString("plain")
		}
	}
	for _, format := range []string{"csv", "tsv", "json", "ltsv"} {
		out := render(t, tbl, format)
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		wantLines := rows
		if format == "csv" || format == "tsv" {
			wantLines++
		}
		if len(lines) != wantLines {
			t.Fatalf("%s: got %d lines, want %d", format, len(lines), wantLines)
		}
		last := lines[len(lines)-1]
		if !strings.Contains(last, "8241") {
			t.Errorf("%s: last line %q missing final row id", format, last)
		}
	}
}
