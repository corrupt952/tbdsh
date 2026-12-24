package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLastTable_NothingYet_Fails(t *testing.T) {
	s, _, _ := newCSVSession(t)
	if _, code, err := s.EvalString(context.Background(), `$_`); err == nil || code == 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestLastTable_AfterAQuery_IsReusedAndSurvivesAFailure(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newCSVSession(t)
	csvPath := filepath.Join(t.TempDir(), "req.csv")
	csvData := "path,status,bytes\n/a,200,100\n/b,500,400\n/c,502,250\n/d,404,50\n"
	if err := os.WriteFile(csvPath, []byte(csvData), 0o644); err != nil {
		t.Fatal(err)
	}

	first, code, err := s.EvalString(ctx, `from-csv `+csvPath)
	if err != nil || code != 0 || first.RowCount() != 4 {
		t.Fatalf("from-csv: code=%d err=%v tbl=%v", code, err, first)
	}
	agg, code, err := s.EvalString(ctx, `$_ | where status >= 500 | agg count=count() total=sum(bytes)`)
	if err != nil || code != 0 || agg.RowCount() != 1 {
		t.Fatalf("$_: code=%d err=%v", code, err)
	}
	var out bytes.Buffer
	_ = agg.PrintFormatted(&out, 0, "csv", false, true)
	if !strings.Contains(out.String(), "2,650") {
		t.Fatalf("got %q, want count 2 and total 650", out.String())
	}
	taken, code, err := s.EvalString(ctx, `last | take 1`)
	if err != nil || code != 0 || taken.RowCount() != 1 {
		t.Fatalf("last: code=%d err=%v", code, err)
	}
	if _, _, err := s.EvalString(ctx, `$_ | where (`); err == nil {
		t.Fatalf("a broken expression did not fail")
	}
	if got := s.LastTable(); got == nil || got.RowCount() != 1 {
		t.Fatalf("the failed query replaced the last table: %v", got)
	}
}
