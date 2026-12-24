package formats

import (
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestTableFromLines_LineOverFourMiB_KeepsAllLines(t *testing.T) {
	long := strings.Repeat("x", 5*1024*1024)
	tbl := TableFromLines([]byte("first\r\n" + long + "\n\nlast"))
	if tbl.RowCount() != 4 {
		t.Fatalf("rows = %d, want 4", tbl.RowCount())
	}
	c := &tbl.Cols[0]
	if c.StrAt(0) != "first" || len(c.StrAt(1)) != len(long) || c.StrAt(2) != "" || c.StrAt(3) != "last" {
		t.Fatalf("unexpected lines: %q %d %q %q", c.StrAt(0), len(c.StrAt(1)), c.StrAt(2), c.StrAt(3))
	}
}

func TestConfigReaders_LineOverSixteenMiB_KeepsValue(t *testing.T) {
	long := strings.Repeat("x", 17*1024*1024)
	for name, parse := range map[string]func() (*table.Table, error){
		"toml": func() (*table.Table, error) { return ParseTOMLTable([]byte("a = \"" + long + "\"\n")) },
		"yaml": func() (*table.Table, error) { return ParseYAMLTable([]byte("a: " + long + "\n")) },
	} {
		tbl, err := parse()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := len(flatValue(t, tbl, "a")); got != len(long) {
			t.Fatalf("%s: len = %d", name, got)
		}
	}
	tbl, err := ParseJSONTable([]byte("{\"a\":1}\n{\"a\":2,\"b\":\"" + long + "\"} {}\n"))
	if err == nil {
		t.Fatalf("expected error for two objects on a line, got %d rows", tbl.RowCount())
	}
}

func TestReaders_LeadingBOM_IsRemoved(t *testing.T) {
	const bom = "\ufeff"
	first := func(tbl *table.Table) string { return tbl.Cols[0].Name }
	cases := []struct {
		name, want string
		got        func() (string, error)
	}{
		{"csv", "a", func() (string, error) {
			tbl, err := ParseDelimited(strings.NewReader(bom+"a,b\n1,2\n"), ',')
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"csv quoted header", "a", func() (string, error) {
			tbl, err := ParseDelimited(strings.NewReader(bom+"\"a\",b\n1,2\n"), ',')
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"tsv", "a", func() (string, error) {
			tbl, err := ParseDelimited(strings.NewReader(bom+"a\tb\n1\t2\n"), '\t')
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"multibyte delimiter", "a", func() (string, error) {
			tbl, err := ParseDelimited(strings.NewReader(bom+"a§b\n1§2\n"), '§')
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"unquoted fast", "a", func() (string, error) {
			return first(parseUnquotedDelimited([]byte(bom+"a,b\n1,2\n"), ',')), nil
		}},
		{"ltsv", "a", func() (string, error) {
			tbl, err := ParseLTSVTable([]byte(bom + "a:1\tb:2\n"))
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"json", "a", func() (string, error) {
			tbl, err := ParseJSONTable([]byte(bom + `[{"a":1}]`))
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"ndjson", "a", func() (string, error) {
			tbl, err := ParseJSONTable([]byte(bom + "{\"a\":1}\n{\"a\":2}\n"))
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"toml", "a", func() (string, error) {
			tbl, err := ParseTOMLTable([]byte(bom + "a = 1\n"))
			if err != nil {
				return "", err
			}
			return tbl.Cols[1].StrAt(0), nil
		}},
		{"toml nested", "a", func() (string, error) {
			tbl, err := ParseTOMLTableNested([]byte(bom + "a = 1\n"))
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"yaml", "a", func() (string, error) {
			tbl, err := ParseYAMLTable([]byte(bom + "a: 1\n"))
			if err != nil {
				return "", err
			}
			return tbl.Cols[1].StrAt(0), nil
		}},
		{"yaml nested", "a", func() (string, error) {
			tbl, err := ParseYAMLTableNested([]byte(bom + "a: 1\n"))
			if err != nil {
				return "", err
			}
			return first(tbl), nil
		}},
		{"lines", "a", func() (string, error) {
			return TableFromLines([]byte(bom + "a\n")).Cols[0].StrAt(0), nil
		}},
	}
	for _, c := range cases {
		got, err := c.got()
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
