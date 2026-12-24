package engine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

func runQueryTable(t *testing.T, dir, cmd string) *table.Table {
	t.Helper()
	var stdout, stderr bytes.Buffer
	s := NewSession(Options{
		Stdout: &stdout,
		Stderr: &stderr,
		Stdin:  strings.NewReader(""),
	})
	s.cwd = dir
	res := s.Exec(context.Background(), cmd)
	if res.Err != nil {
		t.Fatalf("cmd %q failed: %v (stderr=%s)", cmd, res.Err, stderr.String())
	}
	if res.ExitCode != 0 {
		t.Fatalf("cmd %q exit=%d (stderr=%s)", cmd, res.ExitCode, stderr.String())
	}
	return res.Table
}

func TestParseNDJSONFastCorrectnessAndFallback(t *testing.T) {
	input := strings.Join([]string{
		`{"id":1,"name":"alpha\nline","ok":true,"score":10,"meta":{"k":"v"},"tags":["a","b"]}`,
		`{"id":2,"name":"caf\u00e9","ok":false,"score":2.5,"extra":"new","id":20}`,
		`{"id":3,"name":"emoji \uD83D\uDE00","ok":null,"score":3,"meta":{"k2":"v2"}}`,
	}, "\n")

	tbl, err := formats.ParseJSONTable([]byte(input))
	if err != nil {
		t.Fatalf("parseJSONTable failed: %v", err)
	}
	if tbl.RowCount() != 3 {
		t.Fatalf("expected 3 rows, got %d", tbl.RowCount())
	}
	if tbl.Cols[tbl.FindCol("id")].Type != table.ColI64 {
		t.Fatalf("expected id ColI64, got %v", tbl.Cols[tbl.FindCol("id")].Type)
	}
	if tbl.Cols[tbl.FindCol("score")].Type != table.ColF64 {
		t.Fatalf("expected score ColF64, got %v", tbl.Cols[tbl.FindCol("score")].Type)
	}
	if tbl.Cols[tbl.FindCol("ok")].Type != table.ColBool {
		t.Fatalf("expected ok ColBool, got %v", tbl.Cols[tbl.FindCol("ok")].Type)
	}
	if got := tbl.Cols[tbl.FindCol("id")].I64[1]; got != 20 {
		t.Fatalf("expected duplicate key last-wins id=20, got %d", got)
	}
	nameCol := &tbl.Cols[tbl.FindCol("name")]
	if nameCol.StrAt(0) != "alpha\nline" {
		t.Fatalf("row 0 name=%q", nameCol.StrAt(0))
	}
	if nameCol.StrAt(1) != "café" {
		t.Fatalf("row 1 name=%q", nameCol.StrAt(1))
	}
	if nameCol.StrAt(2) != "emoji 😀" {
		t.Fatalf("row 2 name=%q", nameCol.StrAt(2))
	}
	metaCol := &tbl.Cols[tbl.FindCol("meta")]
	if metaCol.StrAt(0) != `{"k":"v"}` || !metaCol.IsNull(1) || metaCol.StrAt(2) != `{"k2":"v2"}` {
		t.Fatalf("unexpected meta col values")
	}

	pretty := "{\n  \"a\": 1,\n  \"b\": \"hello\"\n}"
	ptbl, err := formats.ParseJSONTable([]byte(pretty))
	if err != nil {
		t.Fatalf("pretty JSON failed: %v", err)
	}
	if ptbl.RowCount() != 1 || ptbl.Cols[ptbl.FindCol("a")].I64[0] != 1 {
		t.Fatalf("unexpected pretty JSON result")
	}
}

func TestParseJSONTable_ManyLines_ReadsEveryRow(t *testing.T) {
	const n = 200000
	var buf bytes.Buffer
	buf.Grow(n * 80)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&buf, `{"id":%d,"region":"us-%d","status":%d,"amount":%d,"latency":%.2f}`+"\n",
			i, i%4, 200+(i%3)*100, (i%50)+1, float64(i%100)*0.5)
	}
	data := buf.Bytes()

	tbl, err := formats.ParseJSONTable(data)
	if err != nil {
		t.Fatalf("parseJSONTable 200k failed: %v", err)
	}
	if tbl.RowCount() != n {
		t.Fatalf("expected %d rows, got %d", n, tbl.RowCount())
	}
}

func TestOpGetDeepNestedPathsAndWildcards(t *testing.T) {
	dir := t.TempDir()
	jsonl := strings.Join([]string{
		`{"user":{"profile":{"name":"alice"}},"items":[{"sku":"A1"},{"sku":"A2"}],"messages":[{"tool_calls":[{"name":"read_file","args":"x"},{"name":"grep","args":"y"}]},{"tool_calls":[{"name":"bash","args":"z"}]}]}`,
		`{"user":{"profile":{"name":"bob"}},"items":[{"sku":"B1"},{"sku":"B2"}],"messages":[{"tool_calls":[{"name":"edit_file","args":"w"}]}]}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(jsonl), 0644); err != nil {
		t.Fatal(err)
	}

	tName := runQueryTable(t, dir, "open events.jsonl | get user.profile.name")
	if len(tName.Cols) != 1 || tName.Cols[0].Name != "name" || tName.RowCount() != 2 {
		t.Fatalf("unexpected user.profile.name table: cols=%d rows=%d", len(tName.Cols), tName.RowCount())
	}
	if tName.Cols[0].StrAt(0) != "alice" || tName.Cols[0].StrAt(1) != "bob" {
		t.Fatalf("unexpected names: %q, %q", tName.Cols[0].StrAt(0), tName.Cols[0].StrAt(1))
	}

	tSku := runQueryTable(t, dir, "open events.jsonl | get items[1].sku")
	if len(tSku.Cols) != 1 || tSku.Cols[0].Name != "sku" || tSku.RowCount() != 2 {
		t.Fatalf("unexpected items[1].sku table: cols=%d rows=%d", len(tSku.Cols), tSku.RowCount())
	}
	if tSku.Cols[0].StrAt(0) != "A2" || tSku.Cols[0].StrAt(1) != "B2" {
		t.Fatalf("unexpected skus: %q, %q", tSku.Cols[0].StrAt(0), tSku.Cols[0].StrAt(1))
	}

	tTools := runQueryTable(t, dir, "open events.jsonl | get messages[].tool_calls[].name")
	wantTools := []string{"read_file", "grep", "bash", "edit_file"}
	if len(tTools.Cols) != 1 || tTools.Cols[0].Name != "value" || tTools.RowCount() != len(wantTools) {
		t.Fatalf("unexpected wildcard leaf table: col=%q rows=%d", tTools.Cols[0].Name, tTools.RowCount())
	}
	for i, w := range wantTools {
		if got := tTools.Cols[0].StrAt(i); got != w {
			t.Fatalf("row %d: got %q want %q", i, got, w)
		}
	}

	tObjs := runQueryTable(t, dir, "open events.jsonl | get messages[].tool_calls[]")
	if len(tObjs.Cols) != 2 || tObjs.RowCount() != 4 {
		t.Fatalf("unexpected wildcard object table: cols=%d rows=%d", len(tObjs.Cols), tObjs.RowCount())
	}
	if tObjs.Cols[tObjs.FindCol("name")].StrAt(0) != "read_file" || tObjs.Cols[tObjs.FindCol("args")].StrAt(3) != "w" {
		t.Fatalf("unexpected wildcard object values")
	}
}
