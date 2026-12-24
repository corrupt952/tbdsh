package formats

import "testing"

func TestParseJSONTable_EscapeAfterPlainString_KeepsEarlierValue(t *testing.T) {
	cases := []struct{ name, in, column, want string }{
		{"value", "{\"a\":\"xyz\",\"b\":\"\\u0041\\u0042\"}\n{\"a\":\"q\",\"b\":\r\"c\"}\n", "a", "xyz"},
		{"key", "{\"abc\":1,\"\\u0041\\u0042\":2}\n{\"abc\":3,\"d\":\r4}\n", "abc", "1"},
	}
	for _, c := range cases {
		tbl, err := ParseJSONTable([]byte(c.in))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		i := tbl.FindCol(c.column)
		if i < 0 {
			t.Fatalf("%s: column %q is missing from %s", c.name, c.column, columnNames(tbl))
		}
		if got := tbl.Cols[i].CellRawString(0); got != c.want {
			t.Errorf("%s: %s = %q, want %q", c.name, c.column, got, c.want)
		}
	}
}
