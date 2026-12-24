package formats

import "testing"

func TestParseYAMLTable_BlockScalar_AppliesIndentAndChomping(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"literal clip", "k: |\n  a\n   b\n\n  # c\n\nz: 1\n", "a\n b\n\n# c\n"},
		{"literal strip", "k: |-\n  a\n  b\n\nz: 1\n", "a\nb"},
		{"literal keep", "k: |+\n  a\n\n\nz: 1\n", "a\n\n\n"},
		{"folded clip", "k: >\n  a\n  b\n\n  c\n    more\n    more2\n  d\n\nz: 1\n", "a b\nc\n  more\n  more2\nd\n"},
		{"folded strip", "k: >-\n  a\n  b\nz: 1\n", "a b"},
		{"folded keep", "k: >+\n  a\n  b\n\nz: 1\n", "a b\n\n"},
		{"indent indicator", "k: |2-\n    a\n  b\nz: 1\n", "  a\nb"},
		{"leading blank", "k: |\n\n  a\nz: 1\n", "\na\n"},
		{"header comment", "k: | # note\n  a\nz: 1\n", "a\n"},
		{"empty", "k: |\nz: 1\n", ""},
		{"at end of input", "z: 1\nk: |\n  a", "a"},
	}
	for _, c := range cases {
		tbl, err := ParseYAMLTable([]byte(c.in))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := flatValue(t, tbl, "k"); got != c.want {
			t.Fatalf("%s: flat = %q, want %q", c.name, got, c.want)
		}
		if got := flatValue(t, tbl, "z"); got != "1" {
			t.Fatalf("%s: z = %q", c.name, got)
		}
		nested, err := ParseYAMLTableNested([]byte(c.in))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := cellString(t, nested, "k"); got != c.want {
			t.Fatalf("%s: nested = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseYAMLTable_BlockScalarInList_KeepsContent(t *testing.T) {
	in := "steps:\n  - run: |\n      echo a\n      echo b\n    name: x\n  - |-\n    bare\n"
	tbl, err := ParseYAMLTable([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := flatValue(t, tbl, "run"); got != "echo a\necho b\n" {
		t.Fatalf("run = %q", got)
	}
	if got := flatValue(t, tbl, "-"); got != "bare" {
		t.Fatalf("- = %q", got)
	}
	nested, err := ParseYAMLTableNested([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cellString(t, nested, "steps"), `[{"name":"x","run":"echo a\necho b\n"},"bare"]`; got != want {
		t.Fatalf("steps = %q, want %q", got, want)
	}
}
