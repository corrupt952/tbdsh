package formats

import (
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func flatValue(t *testing.T, tbl *table.Table, key string) string {
	t.Helper()
	k, v := tbl.FindCol("key"), tbl.FindCol("value")
	for i := 0; i < tbl.RowCount(); i++ {
		if tbl.Cols[k].StrAt(i) == key {
			return tbl.Cols[v].StrAt(i)
		}
	}
	t.Fatalf("key %q not found in %d rows", key, tbl.RowCount())
	return ""
}

func cellString(t *testing.T, tbl *table.Table, name string) string {
	t.Helper()
	ci := tbl.FindCol(name)
	if ci < 0 {
		t.Fatalf("column %q not found", name)
	}
	return tbl.Cols[ci].CellRawString(0)
}

const tomlMultilineArray = `xs = [
  "a", # first ]
  "b,c",
  # only a comment
  [1,
   2],
]
after = 1
`

func TestParseTOMLTable_MultilineArray_KeepsElements(t *testing.T) {
	tbl, err := ParseTOMLTable([]byte(tomlMultilineArray))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := flatValue(t, tbl, "xs"), `["a", "b,c", [1, 2]]`; got != want {
		t.Fatalf("xs = %q, want %q", got, want)
	}
	if got := flatValue(t, tbl, "after"); got != "1" {
		t.Fatalf("after = %q", got)
	}
}

func TestParseTOMLTableNested_MultilineArray_KeepsElements(t *testing.T) {
	tbl, err := ParseTOMLTableNested([]byte(tomlMultilineArray))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cellString(t, tbl, "xs"), `["a","b,c",[1,2]]`; got != want {
		t.Fatalf("xs = %q, want %q", got, want)
	}
}

func TestParseTOMLTable_MultilineString_KeepsContent(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"basic", "s = \"\"\"\nline1\n  # not a comment\n\"\"\"\n", "line1\n  # not a comment\n"},
		{"literal", "s = '''\nC:\\temp\n[not.a.table]\n'''\n", "C:\\temp\n[not.a.table]\n"},
		{"same line", "s = \"\"\"a\"b\"\"\" # c\n", "a\"b"},
		{"continuation", "s = \"\"\"\\\n   one \\\n\n   two\"\"\"\n", "one two"},
		{"escapes", "s = \"\"\"\ta\\tb \\u00e9\"\"\"\n", "\ta\tb é"},
		{"quotes at end", "s = \"\"\"x\"\"\"\"\"\n", "x\"\""},
		{"crlf", "s = '''\r\na\r\nb'''\r\n", "a\nb"},
	}
	for _, c := range cases {
		tbl, err := ParseTOMLTable([]byte(c.in))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := flatValue(t, tbl, "s"); got != c.want {
			t.Fatalf("%s: flat = %q, want %q", c.name, got, c.want)
		}
		nested, err := ParseTOMLTableNested([]byte(c.in))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := cellString(t, nested, "s"); got != c.want {
			t.Fatalf("%s: nested = %q, want %q", c.name, got, c.want)
		}
	}
}
