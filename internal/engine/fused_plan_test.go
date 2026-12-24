package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFusedPrefix_OnlyPlainOpenOfOneFile_IsPlanned(t *testing.T) {
	s := NewSession(Options{})
	cases := map[string]int{
		"open a.csv | where v > 1":                          2,
		"open a.csv | agg count()":                          2,
		"open 'a b.csv' | where v > 1 | agg count() | sort": 3,
		"read a.csv | where v > 1 | take 1":                 2,
		`open "a.csv" | where v > 1 > out.csv`:              0,
		"open a.csv | where v > 1 > out.csv":                0,
		"open a.csv":                                        0,
		"open a.csv | take 1":                               0,
		"open a.txt | where line == 1":                      0,
		"open *.csv | where v > 1":                          0,
		"open {a,b}.csv | where v > 1":                      0,
		"open $f.csv | where v > 1":                         0,
		"open -x.csv | where v > 1":                         0,
		"open a.csv b.csv | where v > 1":                    0,
		"open a.csv > b.csv | where v > 1":                  0,
		"V=1 open a.csv | where v > 1":                      0,
		"@node open a.csv | where v > 1":                    0,
		"open a.csv | agg p95(v)":                           0,
	}
	for src, want := range cases {
		_, consumed, ok := s.planFusedPrefix(pipelineCommands(t, src))
		if !ok {
			consumed = 0
		}
		if consumed != want {
			t.Errorf("%s: planned %d stages, want %d", src, consumed, want)
		}
	}
}

func TestFusedPlan_CancelledContext_ReturnsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.csv")
	if err := os.WriteFile(path, []byte("v\n1\n2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, _, ok := NewSession(Options{}).planFusedPrefix(pipelineCommands(t, "open "+path+" | where v > 1"))
	if !ok {
		t.Fatal("the query was not planned")
	}
	if tbl, ok := plan.run(context.Background()); !ok || tbl.RowCount() != 1 {
		t.Fatalf("run = %v, %v, want one row", tbl, ok)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if tbl, ok := plan.run(ctx); ok {
		t.Fatalf("a cancelled run returned %v", tbl)
	}
}
