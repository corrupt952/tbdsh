package formats

import (
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

type errorCase struct{ in, line string }

func checkErrorLines(t *testing.T, cases []errorCase, parsers ...func([]byte) (*table.Table, error)) {
	t.Helper()
	for _, c := range cases {
		for _, parse := range parsers {
			_, err := parse([]byte(c.in))
			if err == nil {
				t.Errorf("%q: expected error", c.in)
			} else if !strings.Contains(err.Error(), ": "+c.line+": ") {
				t.Errorf("%q: error %q does not name %s", c.in, err, c.line)
			}
		}
	}
}

func TestParseTOMLTable_UnreadableInput_ReturnsErrorWithLine(t *testing.T) {
	checkErrorLines(t, []errorCase{
		{"a = 1\nhello\n", "line 2"},
		{"= 1\n", "line 1"},
		{"[]\n", "line 1"},
		{"a = 1\nxs = [1, 2\n", "line 2"},
		{"xs = [\n1\nnext = 2\n", "line 3"},
		{"xs = [\n  [\n    1,\n", "line 2"},
		{"s = \"\"\"abc\n\n\n", "line 1"},
		{"a = 1\nxs = [\n  '''x\n\n", "line 3"},
		{"s = '''a''' junk\n", "line 1"},
		{"xs = [\n1,\n] junk\n", "line 3"},
		{"t = {a = 1\n", "line 1"},
	}, ParseTOMLTable, ParseTOMLTableNested)
}

func TestParseYAMLTable_UnreadableInput_ReturnsErrorWithLine(t *testing.T) {
	checkErrorLines(t, []errorCase{
		{"hello\n", "line 1"},
		{"\v:", "line 1"},
		{"\"hello\"\n", "line 1"},
		{"a: 1\nhello\n", "line 2"},
		{"a: 1\nk:v\n", "line 2"},
		{"a:\n  b: 1\nk:v\n", "line 3"},
		{"a: 1\n  b: 2\n", "line 2"},
		{"a: b: c\n", "line 1"},
		{"a:\n  b: 1\n  - x\n", "line 3"},
		{"z: 1\na: [1,\n  2\n", "line 2"},
		{"a: {b: 1\n", "line 1"},
		{"z: 1\na: \"x\n\n", "line 2"},
		{"a: 'x' y\n", "line 1"},
		{"k: |\n    a\n  b\n", "line 1"},
		{"a: {{x}}\n", "line 1"},
		{"a: 1\n{{x}}: 2\n", "line 2"},
		{"a: [[b]: 1]\n", "line 1"},
		{"? a\n: b\n", "line 1"},
		{"a: &x 1\n", "line 1"},
		{"a: 1\nb: *x\n", "line 2"},
		{"<<: *x\n", "line 1"},
		{"a: !Ref b\n", "line 1"},
		{"a: [!!str 1]\n", "line 1"},
		{"--- !tag\na: 1\n", "line 1"},
		{"- &x\n  a: 1\n", "line 1"},
		{"&k a: 1\n", "line 1"},
	}, ParseYAMLTable, ParseYAMLTableNested)
}

func TestParseYAMLTableNested_TopLevelList_ReturnsErrorWithLine(t *testing.T) {
	checkErrorLines(t, []errorCase{{"- x\n", "line 1"}, {"# c\n[1, 2]\n", "line 2"}}, ParseYAMLTableNested)
	tbl, err := ParseYAMLTable([]byte("- x\n- y\n"))
	if err != nil || flatRows(tbl) != "|-|x\n|-|y" {
		t.Fatalf("flat top-level list: %v", err)
	}
}

func TestParseTOMLTable_EmptyListElement_ReturnsError(t *testing.T) {
	for _, input := range []string{"a = [1,,2]", "a = [,]", "a = [,1]", "a = {x = 1,, y = 2}", "a = [[1,,2]]"} {
		if tbl, err := ParseTOMLTable([]byte(input)); err == nil {
			t.Errorf("ParseTOMLTable(%q) = %v, want an error", input, snapshot(tbl))
		}
	}
}

func TestParseTOMLTableNested_TrailingComma_IsAccepted(t *testing.T) {
	tbl, err := ParseTOMLTableNested([]byte("a = [1, [2,], ]\nb = []"))
	if err != nil {
		t.Fatal(err)
	}
	if got := [2]string{tbl.Cols[0].StrAt(0), tbl.Cols[1].StrAt(0)}; got != [2]string{"[1,[2]]", "[]"} {
		t.Errorf("values = %q", got)
	}
}
