package formats

import (
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func flatRows(tbl *table.Table) string {
	var rows []string
	for i := 0; i < tbl.RowCount(); i++ {
		v := tbl.Cols[2].StrAt(i)
		if tbl.Cols[2].IsNull(i) {
			v = "<null>"
		}
		rows = append(rows, tbl.Cols[0].StrAt(i)+"|"+tbl.Cols[1].StrAt(i)+"|"+v)
	}
	return strings.Join(rows, "\n")
}

func nestedCells(tbl *table.Table) string {
	var cells []string
	for _, c := range tbl.Cols {
		v := c.CellRawString(0)
		if c.IsNull(0) {
			v = "<null>"
		}
		cells = append(cells, c.Name+"="+v)
	}
	return strings.Join(cells, "\n")
}

type yamlCase struct{ name, in, flat, nested string }

func checkYAML(t *testing.T, cases []yamlCase) {
	t.Helper()
	for _, c := range cases {
		tbl, err := ParseYAMLTable([]byte(c.in))
		if err != nil {
			t.Errorf("%s: flat: %v", c.name, err)
		} else if got := flatRows(tbl); got != c.flat {
			t.Errorf("%s: flat = %q, want %q", c.name, got, c.flat)
		}
		tbl, err = ParseYAMLTableNested([]byte(c.in))
		if c.nested == "" {
			continue
		}
		if err != nil {
			t.Errorf("%s: nested: %v", c.name, err)
		} else if got := nestedCells(tbl); got != c.nested {
			t.Errorf("%s: nested = %q, want %q", c.name, got, c.nested)
		}
	}
}

func TestParseYAMLTable_MultilineScalar_IsFolded(t *testing.T) {
	checkYAML(t, []yamlCase{
		{"plain", "d: foo\n  bar\n\n  baz # c\nz: 1\n", "|d|foo bar\nbaz\n|z|1", "d=foo bar\nbaz\nz=1"},
		{"on next line", "d:\n  foo\n  bar\nz: 1\n", "|d|foo bar\n|z|1", "d=foo bar\nz=1"},
		{"list item", "- foo\n  bar\n- b\n", "|-|foo bar\n|-|b", ""},
		{"double quoted", "d: \"foo\n  # bar\n\n  b: z \\\n  end\"\nz: 1\n", "|d|foo # bar\nb: z end\n|z|1", "d=foo # bar\nb: z end\nz=1"},
		{"single quoted", "d: 'it\n  is' # c\n", "|d|it is", "d=it is"},
		{"apostrophe in plain", "don't: it's # c\n", "|don't|it's", "don't=it's"},
		{"hash without space", "url: http://x/a#b\n", "|url|http://x/a#b", "url=http://x/a#b"},
		{"block on next line", "d:\n  |\n  a\n", "|d|a\n", "d=a\n"},
	})
}

func TestParseYAMLTable_MultilineFlow_IsReadToTheEnd(t *testing.T) {
	checkYAML(t, []yamlCase{
		{"sequence", "a: [\n  1, # one ]\n  \"b]\",\n]\nz: 1\n", "|a|[1, \"b]\"]\n|z|1", "a=[1,\"b]\"]\nz=1"},
		{"mapping", "a: {\n  b: 1,\n  c: [x,\n      y]\n}\n", "|a|{b: 1, c: [x, y]}", "a={\"b\":1,\"c\":[\"x\",\"y\"]}"},
		{"on next line", "a:\n  [1,\n   2]\n", "|a|[1, 2]", "a=[1,2]"},
	})
}

func TestParseYAMLTableNested_FlowMapping_KeepsEntries(t *testing.T) {
	checkYAML(t, []yamlCase{
		{"block value", "a: {b: 1, c: 'd', e: , f}\n", "|a|{b: 1, c: 'd', e: , f}", "a={\"b\":1,\"c\":\"d\",\"e\":null,\"f\":null}"},
		{"json style", "a: {\"b\":1}\nl: [k: v]\n", "|a|{\"b\":1}\n|l|[k: v]", "a={\"b\":1}\nl=[{\"k\":\"v\"}]"},
		{"whole document", "{\n  \"a\": 1,\n  \"b\": [2]\n}\n", "|a|1\n|b|[2]", "a=1\nb=[2]"},
	})
}

func TestParseYAMLTable_NullValue_IsDistinctFromEmptyString(t *testing.T) {
	checkYAML(t, []yamlCase{
		{"block", "a:\nb: ~\nc: null\nd: \"\"\ne: ''\nf: \"null\"\n", "|a|<null>\n|b|<null>\n|c|<null>\n|d|\n|e|\n|f|null",
			"a=<null>\nb=<null>\nc=<null>\nd=\ne=\nf=null"},
		{"list", "l:\n- ~\n- null\n- \"\"\n-\n", "l|-|<null>\nl|-|<null>\nl|-|\nl|-|<null>", "l=[null,null,\"\",null]"},
		{"flow document", "{a: ~, b: '', c}\n", "|a|<null>\n|b|\n|c|<null>", "a=<null>\nb=\nc=<null>"},
	})
}

func TestParseTOMLTable_HashWithoutSpace_IsComment(t *testing.T) {
	tbl, err := ParseTOMLTable([]byte("a = 1#c\nb = \"x#y\"#c\nl = [\n 2#c\n]#c\n[t]#c\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := flatRows(tbl), "|a|1\n|b|x#y\n|l|[2]"; got != want {
		t.Fatalf("flat = %q, want %q", got, want)
	}
}

func TestParseYAMLTable_SequenceAtKeyIndent_BelongsToKey(t *testing.T) {
	checkYAML(t, []yamlCase{
		{"top", "k:\n- 1\n- 2\nz: 3\n", "k|-|1\nk|-|2\n|z|3", "k=[1,2]\nz=3"},
		{"maps", "a:\n  b:\n  - n: x\n    p: 1\n  - n: y\n  c: 2\n",
			"a.b|n|x\na.b|p|1\na.b|n|y\na|c|2", "a={\"b\":[{\"n\":\"x\",\"p\":1},{\"n\":\"y\"}],\"c\":2}"},
		{"under item key", "s:\n- a:\n  - 1\n  b: 2\n- c: 3\n", "s|a|\ns.a|-|1\ns|b|2\ns|c|3", "s=[{\"a\":[1],\"b\":2},{\"c\":3}]"},
		{"sibling of item block", "s:\n  - a:\n      x: 1\n    b: 2\n", "s|a|\ns.a|x|1\ns|b|2", "s=[{\"a\":{\"x\":1},\"b\":2}]"},
		{"nested sequence", "s:\n- - a\n  - b\n-\n  c: 1\n-\n", "s|-|a\ns|-|b\ns|c|1\ns|-|<null>", "s=[[\"a\",\"b\"],{\"c\":1},null]"},
		{"keys without value", "on:\n  push:\n  pull:\n", "on|push|<null>\non|pull|<null>", "on={\"pull\":null,\"push\":null}"},
		{"documents", "a: 1\n---\nb: 2\n...\n", "|a|1\n|b|2", "a=1\nb=2"},
	})
}
