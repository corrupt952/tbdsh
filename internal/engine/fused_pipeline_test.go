package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func writeFusedFile(t *testing.T, name, content string) (*Session, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return newFusedTestSession(t, dir), path
}

func evalTable(t *testing.T, s *Session, query string) *table.Table {
	t.Helper()
	tbl, code, err := s.EvalString(context.Background(), query)
	if err != nil || code != 0 {
		t.Fatalf("%s: code=%d err=%v", query, code, err)
	}
	return tbl
}

func TestFusedAgg_GroupOrder_FollowsFirstAppearance(t *testing.T) {
	s, path := writeFusedFile(t, "order.csv", "k,v\nzeta,1\nalpha,2\nmid,3\nalpha,4\n")
	got := evalTable(t, s, "open "+path+" | agg sum(v) by k")
	want := evalTable(t, s, "from-csv "+path+" | agg sum(v) by k")
	if diff := describeTableDifference(got, want); diff != "" {
		t.Error(diff)
	}
	if first := got.Cols[0].StrAt(0); first != "zeta" {
		t.Errorf("first group = %q, want zeta", first)
	}
}

func TestFusedAgg_IntegersWithLeadingZeros_ShareOneGroup(t *testing.T) {
	s, path := writeFusedFile(t, "ids.csv", "id,v\n007,1\n7,2\n8,3\n")
	got := evalTable(t, s, "open "+path+" | agg count() sum(v) by id")
	if got.RowCount() != 2 || got.Cols[0].I64[0] != 7 || got.Cols[1].I64[0] != 2 || got.Cols[2].I64[0] != 3 {
		t.Errorf("unexpected groups: %+v", got.Cols)
	}
}

func TestFusedWhere_BareColumnInsideNot_ReturnsRegularRows(t *testing.T) {
	s, path := writeFusedFile(t, "flags.csv", "ok,v\ntrue,1\nfalse,2\n,3\n")
	got := evalTable(t, s, "open "+path+" | where not ok | agg count() sum(v)")
	if got.Cols[0].I64[0] != 2 || got.Cols[1].I64[0] != 5 {
		t.Errorf("unexpected totals: %+v", got.Cols)
	}
}

func TestFusedWhere_SessionVariableName_UsesVariableValue(t *testing.T) {
	s, path := writeFusedFile(t, "limits.csv", "k,v\na,1\nb,20\nc,30\n")
	s.vars["limit"] = "10"
	got := evalTable(t, s, "open "+path+" | where v > limit | agg count()")
	if got.Cols[0].I64[0] != 2 {
		t.Errorf("count = %d, want 2", got.Cols[0].I64[0])
	}
}

func TestFusedPipeline_AbsentAggregateColumn_ReportsError(t *testing.T) {
	for _, file := range []struct{ name, content string }{
		{"rows.csv", "k,v\na,1\nb,2\n"},
		{"rows.ndjson", "{\"k\":\"a\"}\n{\"k\":\"b\"}\n"},
		{"rows.ltsv", "k:a\nk:b\n"},
	} {
		s, path := writeFusedFile(t, file.name, file.content)
		_, code, err := s.EvalString(context.Background(), "open "+path+" | agg sum(absent)")
		if err == nil || code == 0 || !strings.Contains(err.Error(), `unknown column "absent"`) {
			t.Errorf("%s: code=%d err=%v", file.name, code, err)
		}
	}
}

func TestFusedPipeline_LinesLongerThanChunk_MatchRegularPath(t *testing.T) {
	var b strings.Builder
	b.WriteString("k,pad,v\n")
	for i := 0; i < 200; i++ {
		b.WriteString(pick(i, "a", "b", "c") + "," + strings.Repeat("x", (i%7)*900) + "," + pick(i, "1", "2.5") + "\n")
	}
	s, path := writeFusedFile(t, "long.csv", b.String())
	comparison := newPathComparison(s, path)
	for _, stages := range [][]string{
		{"agg count() sum(v) by k"},
		{`where k == "a"`},
	} {
		if !comparison.usesFusedPath(t, streamsFile, stages) {
			t.Errorf("%v did not use the fused path", stages)
		}
	}
}

func TestFusedPipeline_QuoteAfterTheFirstChunk_UsesRegularPath(t *testing.T) {
	plain := "us,10,plain\n"
	s, path := writeFusedFile(t, "quoted.csv", "region,amount,note\n"+strings.Repeat(plain, 150)+"us,10,\"hello, world\"\n"+strings.Repeat(plain, 49))
	comparison := newPathComparison(s, path)
	for _, mode := range fusedModes {
		if comparison.usesFusedPath(t, mode, []string{"agg count() sum(amount)"}) {
			t.Errorf("%s: a quoted file used the fused path", mode.name)
		}
	}
	got := evalTable(t, s, "open "+path+" | agg count() sum(amount)")
	if got.Cols[0].I64[0] != 200 || got.Cols[1].I64[0] != 2000 {
		t.Errorf("unexpected totals: %+v", got.Cols)
	}
}

func TestStreamedChunks_AnyChunkSize_SplitOnlyAtNewlines(t *testing.T) {
	text := "alpha\nbeta gamma\n\n" + strings.Repeat("z", 50) + "\nend without newline"
	for size := 1; size < 80; size++ {
		chunks := &streamedChunks{reader: strings.NewReader(text), size: size}
		var joined strings.Builder
		for {
			chunk, err := chunks.next(nil)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("size %d: %v", size, err)
			}
			joined.Write(chunk)
			if joined.Len() < len(text) && chunk[len(chunk)-1] != '\n' {
				t.Fatalf("size %d: chunk %q does not end at a newline", size, chunk)
			}
		}
		if joined.String() != text {
			t.Fatalf("size %d: joined %q", size, joined.String())
		}
	}
}

func TestPlainJSONTextEnd_SpecialByteAtAnyOffset_IsFound(t *testing.T) {
	for _, special := range []byte{'"', '\\', '\n', 0x00, 0x1f} {
		for length := 0; length < 40; length++ {
			for at := 0; at <= length; at++ {
				line := []byte(strings.Repeat("é~", length)[:length])
				want := length
				if at < length {
					line[at] = special
					want = at
				}
				if got := plainJSONTextEnd(line, 0); got != want {
					t.Fatalf("byte %#x at %d of %d: got %d, want %d", special, at, length, got, want)
				}
			}
		}
	}
}
