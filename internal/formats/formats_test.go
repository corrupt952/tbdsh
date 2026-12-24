package formats

import (
	"bytes"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestParseDelimitedStrictQuotesAndFastPath(t *testing.T) {
	tbl, err := ParseDelimited(strings.NewReader("name,count,ratio,ok\nalpha,10,1.5,true\nbeta,20,2.5,false\n"), ',')
	if err != nil {
		t.Fatalf("ParseDelimited fast path error: %v", err)
	}
	if tbl.RowCount() != 2 || len(tbl.Cols) != 4 {
		t.Fatalf("unexpected shape: rows=%d cols=%d", tbl.RowCount(), len(tbl.Cols))
	}
	if tbl.Cols[1].Type != table.ColI64 || tbl.Cols[1].I64[1] != 20 {
		t.Fatalf("unexpected count col: %v %v", tbl.Cols[1].Type, tbl.Cols[1].I64)
	}

	if _, err := ParseDelimited(strings.NewReader("a,b\n\"unterminated,2\n"), ','); err == nil {
		t.Fatalf("expected error on unterminated CSV quote, got nil")
	}
}

func TestParseJSONAndLTSVAndSparseGrowth(t *testing.T) {
	ndjson := "{\"id\":1,\"name\":\"a\"}\n{\"id\":2,\"name\":\"b\",\"extra\":3.5}\n"
	tbl, err := ParseJSONTable([]byte(ndjson))
	if err != nil {
		t.Fatalf("ParseJSONTable error: %v", err)
	}
	if tbl.RowCount() != 2 || tbl.FindCol("extra") < 0 {
		t.Fatalf("unexpected NDJSON table: rows=%d cols=%d", tbl.RowCount(), len(tbl.Cols))
	}

	var sb strings.Builder
	sb.WriteString("\t:empty_key\tempty_val:\n")
	for i := 0; i < 64; i++ {
		if i == 0 || i == 63 {
			sb.WriteString("a:1\tsp:ok\n")
		} else {
			sb.WriteString("a:1\n")
		}
	}
	ltbl, err := ParseLTSVTable([]byte(sb.String()))
	if err != nil {
		t.Fatalf("ParseLTSVTable error: %v", err)
	}
	if ltbl.RowCount() != 64 {
		t.Fatalf("expected 64 rows (malformed line skipped), got %d", ltbl.RowCount())
	}
	spIdx := ltbl.FindCol("sp")
	if spIdx < 0 || ltbl.Cols[spIdx].StrAt(0) != "ok" || !ltbl.Cols[spIdx].IsNull(32) || ltbl.Cols[spIdx].StrAt(63) != "ok" {
		t.Fatalf("unexpected sparse LTSV col values")
	}
}

func TestParseTOMLYAMLAndAlignedTable(t *testing.T) {
	tomlTbl, err := ParseTOMLTable([]byte("[server]\nhost = \"localhost\"\nport = 8080\n"))
	if err != nil || tomlTbl.RowCount() == 0 {
		t.Fatalf("ParseTOMLTable failed: err=%v rows=%d", err, tomlTbl.RowCount())
	}
	yamlTbl, err := ParseYAMLTable([]byte("name: tbdsh\nfast: true\n"))
	if err != nil || yamlTbl.RowCount() == 0 {
		t.Fatalf("ParseYAMLTable failed: err=%v rows=%d", err, yamlTbl.RowCount())
	}

	raw := strings.Join([]string{
		"USER       PID  %CPU %MEM COMMAND",
		"root         1   0.1  0.2 /sbin/init",
		"alice     1234  12.5  3.4 /usr/bin/go test",
	}, "\n")
	atbl, err := ParseAlignedTable(nil, raw, nil)
	if err != nil || atbl.RowCount() != 2 || atbl.FindCol("command") < 0 {
		t.Fatalf("ParseAlignedTable failed: err=%v rows=%d", err, atbl.RowCount())
	}

	b, err := FormatTableBytes(atbl, "csv", false)
	if err != nil || !bytes.Contains(b, []byte("alice")) {
		t.Fatalf("FormatTableBytes csv failed: err=%v out=%q", err, string(b))
	}
}
