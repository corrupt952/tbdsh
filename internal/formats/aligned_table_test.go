package formats

import (
	"reflect"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func parseAlignedText(t *testing.T, input string, args ...string) *table.Table {
	t.Helper()
	tbl, err := ParseAlignedTable(nil, input, args)
	if err != nil {
		t.Fatalf("ParseAlignedTable(%q): %v", input, err)
	}
	return tbl
}

func TestParseAlignedTable_ColumnsPaddedByDisplayWidth_SplitsAtTheHeader(t *testing.T) {
	input := "NAME    NOTE      N\n日本語  a b       1\nbob     c d       2\nｱｲｳ     全角 値   3\n"
	want := []columnSnapshot{
		{"name", table.ColStr, []any{"日本語", "bob", "ｱｲｳ"}},
		{"note", table.ColStr, []any{"a b", "c d", "全角 値"}},
		{"n", table.ColI64, []any{int64(1), int64(2), int64(3)}},
	}
	if got := snapshot(parseAlignedText(t, input)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseAlignedTable_WideHeader_SplitsAtTheHeader(t *testing.T) {
	input := "名前      説明\n日本語    a b\nbob       c d\n"
	want := []columnSnapshot{
		{"名前", table.ColStr, []any{"日本語", "bob"}},
		{"説明", table.ColStr, []any{"a b", "c d"}},
	}
	if got := snapshot(parseAlignedText(t, input)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseAlignedTable_ColumnsPaddedByBytes_SplitsAtTheHeader(t *testing.T) {
	input := "NAME          NOTE    N\n日本語     a b     1\n"
	want := []columnSnapshot{
		{"name", table.ColStr, []any{"日本語"}},
		{"note", table.ColStr, []any{"a b"}},
		{"n", table.ColI64, []any{int64(1)}},
	}
	if got := snapshot(parseAlignedText(t, input)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseAlignedTable_UnexpectedArgument_ReturnsError(t *testing.T) {
	_, err := ParseAlignedTable(nil, "a  b\n1  2\n", []string{"ps.txt"})
	if err == nil || !strings.Contains(err.Error(), `"ps.txt"`) {
		t.Errorf("err = %v, want one naming the argument", err)
	}
}
