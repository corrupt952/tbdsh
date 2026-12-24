package formats

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func parseJSONText(t *testing.T, input string) *table.Table {
	t.Helper()
	tbl, err := ParseJSONTable([]byte(input))
	if err != nil {
		t.Fatalf("ParseJSONTable(%q): %v", input, err)
	}
	return tbl
}

func TestParseJSONTable_ObjectNeverClosed_ReturnsError(t *testing.T) {
	for _, input := range []string{"{\"a\":{}\n{\"a\":1}\n", "{\"a\":1}\n{\"b\":[1]\n{}"} {
		if _, err := ParseJSONTable([]byte(input)); err == nil {
			t.Errorf("ParseJSONTable(%q) succeeded, want an error", input)
		}
	}
}

func TestParseJSONTable_ArrayOfObjects_ReadsLikeNDJSON(t *testing.T) {
	lines := []string{
		`{"id":9007199254740993,"nested":{"z":1,"a":[2,3]},"s":"x\ny"}`,
		`{"id":1,"nested":{"z":100000000000000000000,"a":[]},"s":null}`,
	}
	want := []columnSnapshot{
		{"id", table.ColI64, []any{int64(9007199254740993), int64(1)}},
		{"nested", table.ColStr, []any{`{"z":1,"a":[2,3]}`, `{"z":100000000000000000000,"a":[]}`}},
		{"s", table.ColStr, []any{"x\ny", nil}},
	}
	inputs := map[string]string{
		"ndjson":       strings.Join(lines, "\n"),
		"array":        "[" + strings.Join(lines, ",") + "]",
		"pretty array": "[\n  {\n    \"id\": 9007199254740993,\n    \"nested\": {\"z\": 1, \"a\": [2, 3]},\n    \"s\": \"x\\ny\"\n  },\n  " + lines[1] + "\n]\n",
	}
	for name, input := range inputs {
		if got := snapshot(parseJSONText(t, input)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}

func TestParseJSONTable_SingleObject_KeepsIntegerDigits(t *testing.T) {
	got := snapshot(parseJSONText(t, "{\n  \"id\": 9007199254740993\n}\n"))
	want := []columnSnapshot{{"id", table.ColI64, []any{int64(9007199254740993)}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseJSONTable_ArrayWithNullOrEmptyElements_KeepsEveryRow(t *testing.T) {
	got := snapshot(parseJSONText(t, `[null,{},{"a":1},null]`))
	want := []columnSnapshot{{"a", table.ColI64, []any{nil, nil, int64(1), nil}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseJSONTable_ArrayOfNonObjects_ReturnsError(t *testing.T) {
	for _, input := range []string{`[1,2]`, `[{"a":1},[2]]`, `[{"a":1e400}]`, `[{"a":1},]`, `[{"a":1}] x`} {
		if _, err := ParseJSONTable([]byte(input)); err == nil {
			t.Errorf("ParseJSONTable(%q) succeeded, want an error", input)
		}
	}
}

func TestParseJSONTable_StringEscapes_MatchEncodingJSON(t *testing.T) {
	escaped := []string{
		`\"\\\/\b\f\n\r\t`, `\u0041\u00e9\u00E9\u65e5`, `\ud83d\ude00`, `\ud83d`, `\ude00x`,
		`\ud83d\u0041`, `a\u0000b`, `日本語\n`,
	}
	for _, body := range escaped {
		line := `{"k":"` + body + `","` + body + `":1}`
		var want map[string]any
		if err := json.Unmarshal([]byte(line), &want); err != nil {
			t.Fatalf("oracle rejected %s: %v", line, err)
		}
		tbl := parseJSONText(t, line+"\n"+line+"\n")
		if got := tbl.Cols[0].StrAt(1); got != want["k"] {
			t.Errorf("value %s = %q, want %q", body, got, want["k"])
		}
		if _, ok := want[tbl.Cols[1].Name]; !ok {
			t.Errorf("key %s = %q, not among the keys of %q", body, tbl.Cols[1].Name, want)
		}
	}
}

func TestParseJSONTable_BrokenInput_ReturnsError(t *testing.T) {
	for _, line := range []string{
		`{"k":"\q"}`, `{"k":"\u12"}`, `{"k":"\u12zz"}`, `{"k":"a` + "\t" + `b"}`, `{"k":"a}`,
		`{"k":tru}`, `{"k":nul}`, `{"k":fals}`, `{"k":}`, `{"k" 1}`, `{k:1}`, `{"k":1 "j":2}`,
		`{"k":1,}`, `{"k":1}}`, `{"k":1e999}`, `{"k":1-2}`,
	} {
		input := "{\"k\":1}\n" + line + "\n"
		if tbl, err := ParseJSONTable([]byte(input)); err == nil {
			t.Errorf("ParseJSONTable(%q) = %v, want an error", input, snapshot(tbl))
		}
	}
}

func TestParseJSONTable_LargeNDJSON_JoinsChunksWithoutLosingRows(t *testing.T) {
	const rows = 6000
	var b strings.Builder
	want := []columnSnapshot{
		{"id", table.ColI64, []any{}},
		{"ratio", table.ColF64, []any{}},
		{"late", table.ColBool, []any{}},
		{"sparse", table.ColStr, []any{}},
	}
	for i := 0; i < rows; i++ {
		ratio, ratioWant := "3", 3.0
		if i == rows-1 {
			ratio, ratioWant = "0.5", 0.5
		}
		line := fmt.Sprintf(`{"id":%d,"ratio":%s`, i, ratio)
		var late, sparse any
		if i > rows/2 {
			line += fmt.Sprintf(`,"late":%t`, i%2 == 0)
			late = i%2 == 0
		}
		if i%1000 == 7 {
			line += fmt.Sprintf(`,"sparse":"row %d"`, i)
			sparse = fmt.Sprintf("row %d", i)
		}
		b.WriteString(line + "}\n")
		for c, v := range []any{int64(i), ratioWant, late, sparse} {
			want[c].Cells = append(want[c].Cells, v)
		}
	}
	got := snapshot(parseJSONText(t, b.String()))
	order := []string{}
	for _, c := range got {
		order = append(order, c.Name)
	}
	if !reflect.DeepEqual(order, []string{"id", "ratio", "sparse", "late"}) {
		t.Fatalf("columns = %v", order)
	}
	got[2], got[3] = got[3], got[2]
	for c := range want {
		if !reflect.DeepEqual(got[c], want[c]) {
			t.Errorf("column %s differs (type %s, %d cells)", want[c].Name, got[c].Type, len(got[c].Cells))
		}
	}
}

func TestParseJSONTable_NumbersInATextColumn_KeepTheirSpelling(t *testing.T) {
	spellings := []string{`1234567`, `1.50`, `1e3`, `-0`, `0.0000001`, `9007199254740993`, `true`, `"x"`}
	want := []any{"1234567", "1.50", "1e3", "-0", "0.0000001", "9007199254740993", "true", "x"}
	for shift := range spellings {
		var b strings.Builder
		var rotated []any
		for i := range spellings {
			at := (i + shift) % len(spellings)
			fmt.Fprintf(&b, "{\"a\":%s}\n", spellings[at])
			rotated = append(rotated, want[at])
		}
		col := snapshot(parseJSONText(t, b.String()))[0]
		if col.Type != table.ColStr || !reflect.DeepEqual(col.Cells, rotated) {
			t.Errorf("rotation %d: %s %q, want str %q", shift, col.Type, col.Cells, rotated)
		}
	}
}

func TestParseJSONTable_TextFarFromTheNumbers_KeepsTheirSpelling(t *testing.T) {
	const rows = 8000
	for _, textAt := range []int{0, rows - 1} {
		var b strings.Builder
		for i := 0; i < rows; i++ {
			a, c := "1.50", "1234567"
			switch i {
			case textAt:
				a, c = `"x"`, `"y"`
			case rows / 2:
				c = "2.50"
			}
			fmt.Fprintf(&b, "{\"a\":%s,\"c\":%s}\n", a, c)
		}
		got := snapshot(parseJSONText(t, b.String()))
		other := (textAt + 1) % rows
		if got[0].Cells[other] != "1.50" || got[1].Cells[other] != "1234567" || got[1].Cells[rows/2] != "2.50" || got[0].Cells[textAt] != "x" {
			t.Errorf("text at row %d: %v %v %v", textAt, got[0].Cells[other], got[1].Cells[other], got[1].Cells[rows/2])
		}
	}
}

func TestReaders_IntegerBeyondInt64_IsKeptAsText(t *testing.T) {
	const big, small = "12345678901234567890", "-9223372036854775809"
	want := []any{big, small, "1"}
	csvRows := "a\n" + big + "\n" + small + "\n1\n"
	lateRows := "a\n" + strings.Repeat("1\n", csvInferSampleRows) + big + "\n"
	for name, tbl := range map[string]*table.Table{
		"csv":        parseCSVText(t, csvRows),
		"quoted csv": parseCSVText(t, "\"a\""+csvRows[1:]),
		"ndjson":     parseJSONText(t, fmt.Sprintf("{\"a\":%s}\n{\"a\":%s}\n{\"a\":1}\n", big, small)),
		"json array": parseJSONText(t, fmt.Sprintf(`[{"a":%s},{"a":%s},{"a":1}]`, big, small)),
	} {
		col := snapshot(tbl)[0]
		if col.Type != table.ColStr || !reflect.DeepEqual(col.Cells, want) {
			t.Errorf("%s: %s %v, want str %v", name, col.Type, col.Cells, want)
		}
	}
	late := snapshot(parseCSVText(t, lateRows))[0]
	if late.Type != table.ColStr || late.Cells[csvInferSampleRows] != big || late.Cells[0] != "1" {
		t.Errorf("late big integer: %s %v", late.Type, late.Cells[csvInferSampleRows])
	}
	nested, err := ParseTOMLTableNested([]byte("a = " + big))
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot(nested)[0]; !reflect.DeepEqual(got.Cells, []any{big}) {
		t.Errorf("toml: %s %v", got.Type, got.Cells)
	}
}
