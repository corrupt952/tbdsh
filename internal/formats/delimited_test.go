package formats

import (
	"encoding/csv"
	"fmt"
	"math/rand"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

type columnSnapshot struct {
	Name  string
	Type  table.ColType
	Cells []any
}

func snapshot(tbl *table.Table) []columnSnapshot {
	out := make([]columnSnapshot, len(tbl.Cols))
	for i := range tbl.Cols {
		out[i] = columnSnapshot{Name: tbl.Cols[i].Name, Type: tbl.Cols[i].Type, Cells: []any{}}
	}
	for r := 0; r < tbl.RowCount(); r++ {
		for i, v := range tbl.RowAt(r) {
			out[i].Cells = append(out[i].Cells, v)
		}
	}
	return out
}

func parseCSVText(t *testing.T, input string) *table.Table {
	t.Helper()
	tbl, err := ParseDelimited(strings.NewReader(input), ',')
	if err != nil {
		t.Fatalf("ParseDelimited: %v", err)
	}
	return tbl
}

func TestParseDelimited_LeadingBlankLines_HeaderIsTheFirstTextLine(t *testing.T) {
	for _, input := range []string{"\na,b\n1,2\n", "\r\n\r\na,b\r\n1,2\r\n", "\ufeff\na,b\n1,2"} {
		got := snapshot(parseCSVText(t, input))
		want := []columnSnapshot{
			{"a", table.ColI64, []any{int64(1)}},
			{"b", table.ColI64, []any{int64(2)}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ParseDelimited(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestParseDelimited_ColumnEmptyBeyondTheSample_TakesTheTypeOfItsValues(t *testing.T) {
	cases := []struct {
		name string
		late []string
		typ  table.ColType
		want []any
	}{
		{"integers", []string{"7", "-8"}, table.ColI64, []any{int64(7), int64(-8)}},
		{"integers then a decimal", []string{"7", "2.5"}, table.ColF64, []any{7.0, 2.5}},
		{"booleans", []string{"true", "FALSE"}, table.ColBool, []any{true, false}},
		{"booleans then a number", []string{"true", "3"}, table.ColStr, []any{"true", "3"}},
		{"text", []string{"x", "3"}, table.ColStr, []any{"x", "3"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString("id,v\n")
			for i := 0; i < csvInferSampleRows+10; i++ {
				b.WriteString("1,\n")
			}
			for _, v := range tc.late {
				b.WriteString("1," + v + "\n")
			}
			col := snapshot(parseCSVText(t, b.String()))[1]
			if col.Type != tc.typ {
				t.Fatalf("type = %s, want %s", col.Type, tc.typ)
			}
			if got := col.Cells[len(col.Cells)-len(tc.want):]; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("late values = %#v, want %#v", got, tc.want)
			}
			if col.Cells[0] != nil {
				t.Errorf("empty field = %#v, want null", col.Cells[0])
			}
		})
	}
}

func randomCell(rng *rand.Rand, column, row, rows int) string {
	late := row > rows*2/3
	switch column {
	case 0:
		return strconv.Itoa(row)
	case 1:
		if late && rng.Intn(20) == 0 {
			return "2.5"
		}
		return strconv.Itoa(rng.Intn(100))
	case 2:
		if late && rng.Intn(20) == 0 {
			return "n/a"
		}
		return fmt.Sprintf("%d.50", rng.Intn(10))
	case 3:
		if !late {
			return ""
		}
		return strconv.Itoa(rng.Intn(9))
	case 4:
		if late && rng.Intn(20) == 0 {
			return "1"
		}
		return []string{"true", "FALSE", ""}[rng.Intn(3)]
	}
	return []string{"", "日本語", "a b", "007", "+5"}[rng.Intn(5)]
}

func TestParseDelimited_LargeUnquotedInput_MatchesQuotedReader(t *testing.T) {
	for seed := int64(0); seed < 4; seed++ {
		rng := rand.New(rand.NewSource(seed))
		const rows, columns = 9000, 6
		var b strings.Builder
		b.WriteString("a,b,c,d,e,f\n")
		for r := 0; r < rows; r++ {
			for c := 0; c < columns; c++ {
				if c > 0 {
					b.WriteByte(',')
				}
				b.WriteString(randomCell(rng, c, r, rows))
			}
			b.WriteString([]string{"\n", "\r\n"}[seed%2])
		}
		records, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		raw := make([][]string, columns)
		for _, record := range records[1:] {
			for c, v := range record {
				raw[c] = append(raw[c], v)
			}
		}
		want := snapshot(BuildTableFromColumns(records[0], raw))
		got := snapshot(parseCSVText(t, b.String()))
		for c := range want {
			if !reflect.DeepEqual(got[c], want[c]) {
				t.Errorf("seed %d: column %s differs from the quoted reader (types %s, %s)", seed, want[c].Name, got[c].Type, want[c].Type)
			}
		}
	}
}
