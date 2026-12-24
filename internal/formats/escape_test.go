package formats

import "testing"

func TestParseYAMLTable_QuotedEscapes_AreDecoded(t *testing.T) {
	checkYAML(t, []yamlCase{
		{"single", "a: 'it''s'\n'k''y': ''''\n", "|a|it's\n|k'y|'", "a=it's\nk'y='"},
		{"double", `a: "x\ny\t\"z\"\\ \x41\u00e9\U0001F600\ud83d\ude00\/"` + "\n" + `"k\ty": 1` + "\n",
			"|a|x\ny\t\"z\"\\ Aé😀😀/\n|k\ty|1", "a=x\ny\t\"z\"\\ Aé😀😀/\nk\ty=1"},
		{"named", `a: "\0\a\b\v\f\r\e\N\_\L\P\ "` + "\n", "|a|\x00\a\b\v\f\r\x1b\u0085\u00a0\u2028\u2029 ", ""},
		{"escaped space before fold", "a: \"x\\ \n  y\\\t\n  z\"\n", "|a|x  y\t z", "a=x  y\t z"},
		{"list item", "- \"a\\tb\"\n- 'c''d'\n", "|-|a\tb\n|-|c'd", ""},
		{"flow keeps source", `a: ["x\ty", 'i''s']` + "\n", `|a|["x\ty", 'i''s']`, `a=["x\ty","i's"]`},
		{"flow document", `{"k\ty": "v\n"}` + "\n", "|k\ty|v\n", "k\ty=v\n"},
	})
}

func TestParseTOMLTable_BasicStringEscapes_AreDecoded(t *testing.T) {
	in := `a = "x\ny\t\"z\"\\ \u00e9\U0001F600"` + "\n" +
		`"k\ty" = 'lit\n'` + "\n" +
		`l = ["p\tq", 'r\s']` + "\n" +
		`t = { "m\tn" = "o\tp" }` + "\n"
	tbl, err := ParseTOMLTable([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := "|a|x\ny\t\"z\"\\ é😀\n|k\ty|lit\\n\n" + `|l|["p\tq", 'r\s']` + "\n" + `|t|{ "m\tn" = "o\tp" }`
	if got := flatRows(tbl); got != want {
		t.Fatalf("flat = %q, want %q", got, want)
	}
	tbl, err = ParseTOMLTableNested([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want = "a=x\ny\t\"z\"\\ é😀\nk\ty=lit\\n\n" + `l=["p\tq","r\\s"]` + "\n" + `t={"m\tn":"o\tp"}`
	if got := nestedCells(tbl); got != want {
		t.Fatalf("nested = %q, want %q", got, want)
	}
}

func TestParseTOMLTable_UnknownEscape_ReturnsErrorWithLine(t *testing.T) {
	checkErrorLines(t, []errorCase{
		{`a = "\q"`, "line 1"},
		{"b = 1\na = [\"\\q\"]\n", "line 2"},
		{"a = [\n  \"\\q\",\n]\n", "line 2"},
		{`a = {b = "\x41"}`, "line 1"},
		{`"\q" = 1`, "line 1"},
		{`["\q"]`, "line 1"},
		{`a = "\ud800"`, "line 1"},
		{`a = """\q"""`, "line 1"},
		{`a = "abc`, "line 1"},
		{`a = "b" "c"`, "line 1"},
		{`a = [1] [2]`, "line 1"},
		{`a = [1, 2] x`, "line 1"},
	}, ParseTOMLTable, ParseTOMLTableNested)
}

func TestParseYAMLTable_UnknownEscape_ReturnsErrorWithLine(t *testing.T) {
	checkErrorLines(t, []errorCase{
		{`a: "\q"`, "line 1"},
		{"b: 1\n\"\\q\": 1\n", "line 2"},
		{`a: ["\q"]`, "line 1"},
		{`a: "\u12"`, "line 1"},
		{`- "\'"`, "line 1"},
	}, ParseYAMLTable)
}

func TestParseTOMLTable_Redefinition_ReturnsErrorWithLine(t *testing.T) {
	checkErrorLines(t, []errorCase{
		{"a = 1\na = 2\n", "line 2"},
		{"a = 1\n\"a\" = 2\n", "line 2"},
		{"a = 1\n[a.b]\n", "line 2"},
		{"a = 1\n[a]\n", "line 2"},
		{"a = 1\n[[a]]\n", "line 2"},
		{"a = {b = 1}\n[a.c]\n", "line 2"},
		{"a = 1\na.b = 2\n", "line 2"},
		{"a.b = 2\na = 1\n", "line 2"},
		{"a.b = 1\n[a]\n", "line 2"},
		{"[t]\n[t]\n", "line 2"},
		{"[t]\nk = 1\nk = 2\n", "line 3"},
		{"[a.b]\n[a]\nb.c = 1\n", "line 3"},
		{"[[a]]\n[a]\n", "line 2"},
		{"[a]\n[[a]]\n", "line 2"},
		{"t = {a = 1, a = 2}\n", "line 1"},
		{"t = [\n {a = 1, a = 2},\n]\n", "line 2"},
	}, ParseTOMLTable, ParseTOMLTableNested)
}

func TestParseTOMLTableNested_LegalRepeatedNames_AreRead(t *testing.T) {
	in := "[a.b]\nx = 1\n[a]\ny = 2\n[[p]]\nn = 1\n[p.q]\nz = 1\n[[p]]\nn = 2\n[p.q]\nz = 2\n[f]\nc.d = 1\nc.e = 2\n[f.c.g]\nh = 1\n[i]\nj = {k.l = 1, k.m = 2}\n\"\" = 0\n"
	tbl, err := ParseTOMLTableNested([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := `a={"b":{"x":1},"y":2}` + "\n" +
		`f={"c":{"d":1,"e":2,"g":{"h":1}}}` + "\n" +
		`i={"":0,"j":{"k":{"l":1,"m":2}}}` + "\n" +
		`p=[{"n":1,"q":{"z":1}},{"n":2,"q":{"z":2}}]`
	if got := nestedCells(tbl); got != want {
		t.Fatalf("nested = %q, want %q", got, want)
	}
}
