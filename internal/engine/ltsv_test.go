package engine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestLTSVParseFormatAndIO(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	raw := strings.Join([]string{
		"time:2026-12-23T01:02:03Z\thost:web1\tstatus:200\tbytes:1024\tlatency:12.5\tok:true",
		"time:2026-12-23T01:02:04Z\thost:web2\tstatus:500\tbytes:2048\tlatency:45.0\tok:false\tnote:err:timeout",
		"",
		"badtoken\t:emptylabel\thost:web3\tstatus:404\tbytes:512",
		"time:2026-12-23T01:02:05Z\thost:web1\tstatus:200\tstatus:201\tbytes:\tlatency:0.5\tok:true",
	}, "\r\n") + "\r\n"

	ltsvPath := filepath.Join(dir, "access.ltsv")
	if err := os.WriteFile(ltsvPath, []byte(raw), 0o644); err != nil {
		t.Fatalf("write ltsv: %v", err)
	}

	s := NewSession(Options{})

	tbl, code, err := s.EvalString(ctx, fmt.Sprintf("open %q", ltsvPath))
	if err != nil || code != 0 {
		t.Fatalf("open ltsv failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() != 4 {
		t.Fatalf("expected 4 rows, got %d", tbl.RowCount())
	}

	wantCols := []string{"time", "host", "status", "bytes", "latency", "ok", "note"}
	if len(tbl.Cols) != len(wantCols) {
		t.Fatalf("expected %d cols, got %d (%v)", len(wantCols), len(tbl.Cols), tbl.Cols)
	}
	for i, name := range wantCols {
		if tbl.Cols[i].Name != name {
			t.Fatalf("col %d: want %q, got %q", i, name, tbl.Cols[i].Name)
		}
	}

	if tbl.Cols[2].Type != table.ColI64 {
		t.Fatalf("status col: want ColI64, got %v", tbl.Cols[2].Type)
	}
	if tbl.Cols[3].Type != table.ColI64 {
		t.Fatalf("bytes col: want ColI64, got %v", tbl.Cols[3].Type)
	}
	if tbl.Cols[4].Type != table.ColF64 {
		t.Fatalf("latency col: want ColF64, got %v", tbl.Cols[4].Type)
	}
	if tbl.Cols[5].Type != table.ColBool {
		t.Fatalf("ok col: want ColBool, got %v", tbl.Cols[5].Type)
	}

	if got := tbl.Cols[0].StrAt(0); got != "2026-12-23T01:02:03Z" {
		t.Fatalf("time[0]: got %q", got)
	}
	if got := tbl.Cols[6].StrAt(1); got != "err:timeout" {
		t.Fatalf("note[1]: got %q", got)
	}
	if !tbl.Cols[6].IsNull(0) {
		t.Fatalf("expected note[0] to be null")
	}

	if !tbl.Cols[0].IsNull(2) {
		t.Fatalf("expected time[2] to be null")
	}
	if got := tbl.Cols[1].StrAt(2); got != "web3" {
		t.Fatalf("host[2]: got %q", got)
	}
	if tbl.Cols[2].I64[2] != 404 {
		t.Fatalf("status[2]: got %d", tbl.Cols[2].I64[2])
	}

	if tbl.Cols[2].I64[3] != 201 {
		t.Fatalf("status[3] duplicate last-wins: want 201, got %d", tbl.Cols[2].I64[3])
	}
	if !tbl.Cols[3].IsNull(3) {
		t.Fatalf("expected bytes[3] empty value to be null")
	}

	var out bytes.Buffer
	sOut := NewSession(Options{Stdout: &out})
	res := sOut.Exec(ctx, fmt.Sprintf("from-ltsv %q | to-ltsv", ltsvPath))
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("from-ltsv | to-ltsv failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if !strings.Contains(out.String(), "time:2026-12-23T01:02:03Z\thost:web1") {
		t.Fatalf("unexpected to-ltsv output: %q", out.String())
	}

	outPath := filepath.Join(dir, "out.ltsv")
	res = s.Exec(ctx, fmt.Sprintf("open %q | write %q", ltsvPath, outPath))
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("write ltsv failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	written, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read written ltsv: %v", err)
	}
	if !strings.Contains(string(written), "note:err:timeout") {
		t.Fatalf("written ltsv missing note:err:timeout: %q", string(written))
	}

	sanTbl := table.New()
	sanTbl.AddCol("name", table.ColStr)
	sanTbl.AddCol("msg", table.ColStr)
	sanTbl.Cols[0].PushString("alice")
	sanTbl.Cols[1].PushString("hello\tworld\r\nline2")
	var sanBuf bytes.Buffer
	if err := sanTbl.PrintFormatted(&sanBuf, 0, "ltsv", false, true); err != nil {
		t.Fatalf("PrintFormatted ltsv: %v", err)
	}
	wantSan := "name:alice\tmsg:hello\\tworld\\r\\nline2\n"
	if sanBuf.String() != wantSan {
		t.Fatalf("sanitized ltsv mismatch:\nwant: %q\ngot:  %q", wantSan, sanBuf.String())
	}
}

func TestFusedLTSVEquivalence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ltsvPath := filepath.Join(dir, "big.ltsv")

	var buf strings.Builder
	hosts := []string{"web1", "web2", "web3"}
	statuses := []int{200, 201, 404, 500}
	for i := 0; i < 2000; i++ {
		h := hosts[i%len(hosts)]
		st := statuses[i%len(statuses)]
		b := (i%10)*200*1024 + 100
		if i%17 == 0 {
			fmt.Fprintf(&buf, "time:2026-12-23T01:%02d:%02dZ\thost:%s\tstatus:200\tstatus:500\tregion:us\tunused:foo:bar:%d\r\n",
				(i/60)%60, i%60, h, i)
		} else if i%13 == 0 {
			fmt.Fprintf(&buf, "time:2026-12-23T01:%02d:%02dZ\thost:%s\tstatus:%d\tbytes:%d\tunused:baz:%d\n",
				(i/60)%60, i%60, h, st, b, i)
		} else {
			reg := "us"
			if i%2 == 0 {
				reg = "eu"
			}
			fmt.Fprintf(&buf, "time:2026-12-23T01:%02d:%02dZ\thost:%s\tstatus:%d\tbytes:%d\tregion:%s\tunused:qux:%d\r\n",
				(i/60)%60, i%60, h, st, b, reg, i)
		}
	}
	if err := os.WriteFile(ltsvPath, []byte(buf.String()), 0o644); err != nil {
		t.Fatalf("write big.ltsv: %v", err)
	}

	s := NewSession(Options{})

	cases := []struct {
		name     string
		fused    string
		nonFused string
	}{
		{
			name:     "where_and_agg_by",
			fused:    fmt.Sprintf("open %q | where status >= 400 | agg count(), sum(bytes), max(bytes) by host | sort host", ltsvPath),
			nonFused: fmt.Sprintf("from-ltsv %q | where status >= 400 | agg count(), sum(bytes), max(bytes) by host | sort host", ltsvPath),
		},
		{
			name:     "where_only",
			fused:    fmt.Sprintf("open %q | where status == 500 and host == \"web1\"", ltsvPath),
			nonFused: fmt.Sprintf("from-ltsv %q | where status == 500 and host == \"web1\"", ltsvPath),
		},
		{
			name:     "global_agg",
			fused:    fmt.Sprintf("open %q | agg count(), sum(bytes), min(bytes), max(bytes)", ltsvPath),
			nonFused: fmt.Sprintf("from-ltsv %q | agg count(), sum(bytes), min(bytes), max(bytes)", ltsvPath),
		},
		{
			name:     "multi_col_by",
			fused:    fmt.Sprintf("open %q | agg count(), sum(bytes) by host, region | sort host region", ltsvPath),
			nonFused: fmt.Sprintf("from-ltsv %q | agg count(), sum(bytes) by host, region | sort host region", ltsvPath),
		},
		{
			name:     "is_null",
			fused:    fmt.Sprintf("open %q | where bytes is null | agg count() by host | sort host", ltsvPath),
			nonFused: fmt.Sprintf("from-ltsv %q | where bytes is null | agg count() by host | sort host", ltsvPath),
		},
		{
			name:     "byte_units",
			fused:    fmt.Sprintf("open %q | where bytes > 500KiB | agg count(), sum(bytes) by host | sort host", ltsvPath),
			nonFused: fmt.Sprintf("from-ltsv %q | where bytes > 500KiB | agg count(), sum(bytes) by host | sort host", ltsvPath),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fTbl, fCode, fErr := s.EvalString(ctx, tc.fused)
			if fErr != nil || fCode != 0 {
				t.Fatalf("fused failed: code=%d err=%v", fCode, fErr)
			}
			nTbl, nCode, nErr := s.EvalString(ctx, tc.nonFused)
			if nErr != nil || nCode != 0 {
				t.Fatalf("non-fused failed: code=%d err=%v", nCode, nErr)
			}
			var fBuf, nBuf bytes.Buffer
			if err := fTbl.PrintFormatted(&fBuf, 0, "csv", false, true); err != nil {
				t.Fatalf("format fused: %v", err)
			}
			if err := nTbl.PrintFormatted(&nBuf, 0, "csv", false, true); err != nil {
				t.Fatalf("format non-fused: %v", err)
			}
			if fBuf.String() != nBuf.String() {
				t.Fatalf("mismatch for %s:\nfused:\n%s\nnon-fused:\n%s", tc.name, fBuf.String(), nBuf.String())
			}
		})
	}
}

func TestDUSummarizeAndDepth(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	for _, rel := range []string{"a/b", "c"} {
		if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
	}
	for _, f := range []struct {
		rel  string
		size int
	}{
		{"a/b/file1", 4096},
		{"a/file2", 2048},
		{"c/file3", 1024},
	} {
		if err := os.WriteFile(filepath.Join(root, f.rel), bytes.Repeat([]byte("x"), f.size), 0o644); err != nil {
			t.Fatalf("write %s: %v", f.rel, err)
		}
	}

	s := NewSession(Options{})

	sTbl, code, err := s.EvalString(ctx, fmt.Sprintf("du -s %q", root))
	if err != nil || code != 0 {
		t.Fatalf("du -s failed: code=%d err=%v", code, err)
	}
	if sTbl.RowCount() != 1 {
		t.Fatalf("du -s: expected 1 row, got %d", sTbl.RowCount())
	}
	dIdx := sTbl.FindCol("depth")
	if dIdx < 0 {
		t.Fatalf("du -s missing depth column")
	}
	if sTbl.Cols[dIdx].I64[0] != 0 {
		t.Fatalf("du -s depth: want 0, got %d", sTbl.Cols[dIdx].I64[0])
	}

	dTbl, code, err := s.EvalString(ctx, fmt.Sprintf("du -d 2 %q | where depth == 2 | sort disk_bytes desc", root))
	if err != nil || code != 0 {
		t.Fatalf("du -d 2 pipeline failed: code=%d err=%v", code, err)
	}
	if dTbl.RowCount() == 0 {
		t.Fatalf("expected at least 1 row at depth 2")
	}
	dIdx = dTbl.FindCol("depth")
	for r := 0; r < dTbl.RowCount(); r++ {
		if dTbl.Cols[dIdx].I64[r] != 2 {
			t.Fatalf("row %d: expected depth 2, got %d", r, dTbl.Cols[dIdx].I64[r])
		}
	}
}
