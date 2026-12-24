package formats

import (
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func columnNames(tbl *table.Table) string {
	var names []string
	for _, c := range tbl.Cols {
		names = append(names, c.Name)
	}
	return strings.Join(names, ",")
}

func TestParseFlattenedJSONTable_NestedObjects_KeepDocumentOrder(t *testing.T) {
	cases := []struct{ in, names, first string }{
		{`[{"z":1,"a":{"y":2,"b":{"c":true}},"m":{}},{"n":[1],"z":null}]`, "z,a.y,a.b.c,m,n", "1,2,true,{},"},
		{`{"b":"x","a":{"d":1.5},"b":"y"}`, "b,a.d", "y,1.5"},
		{`[1,"s",{"k":1}]`, "value", "1"},
		{`[]`, "", ""},
	}
	for _, c := range cases {
		for i := 0; i < 50; i++ {
			tbl, err := ParseFlattenedJSONTable([]byte(c.in))
			if err != nil {
				t.Fatalf("%s: %v", c.in, err)
			}
			var first []string
			for _, col := range tbl.Cols {
				first = append(first, col.CellRawString(0))
				if col.IsNull(0) {
					first[len(first)-1] = ""
				}
			}
			if got := columnNames(tbl); got != c.names || strings.Join(first, ",") != c.first {
				t.Fatalf("%s: columns = %s, first row = %q", c.in, got, strings.Join(first, ","))
			}
		}
	}
	for _, in := range []string{"1", `{"a":`} {
		if _, err := ParseFlattenedJSONTable([]byte(in)); err == nil {
			t.Errorf("%q: expected error", in)
		}
	}
}

func TestParseJSONTable_ColumnOrder_IsFirstSeen(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"array", `[{"z":1,"a":{"q":"}"},"m":[1,{"x":2}]},{"b":null,"z":2,"c\u0041":"\""}]`, "z,a,m,b,cA"},
		{"object", "{\n \"z\": 1,\n \"a\": 2,\n \"m\": 3,\n \"b\": 4,\n \"z\": 5\n}", "z,a,m,b"},
		{"ndjson", "{\"z\":1,\"a\":2}\n{\"m\":3,\"b\":4}\n", "z,a,m,b"},
		{"ndjson fallback", "{\"z\":1,\"a\":2}\nnull\n{\"m\":3,\"b\":4}\n", "z,a,m,b"},
	}
	for _, c := range cases {
		for i := 0; i < 50; i++ {
			tbl, err := ParseJSONTable([]byte(c.in))
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if got := columnNames(tbl); got != c.want {
				t.Errorf("%s: columns = %s, want %s", c.name, got, c.want)
				break
			}
		}
	}
}
