package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/formats"
)

type zeroReadReader struct{}

func (zeroReadReader) Read(p []byte) (int, error) { return 0, nil }

func TestDelimitedInput_EmptyFirstCellInASmallFile_IsTheOnlyNull(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("id,val\n0,\n")
	for i := 1; i < 200; i++ {
		fmt.Fprintf(&sb, "%d,row%d\n", i, i)
	}
	tbl, err := formats.ParseDelimited(strings.NewReader(sb.String()), ',')
	if err != nil || tbl.RowCount() != 200 {
		t.Fatalf("err=%v tbl=%v", err, tbl)
	}
	valCol := &tbl.Cols[1]
	if !valCol.IsNull(0) {
		t.Fatalf("row 0 is not null")
	}
	for i := 1; i < 200; i++ {
		if want := fmt.Sprintf("row%d", i); valCol.IsNull(i) || valCol.StrAt(i) != want {
			t.Fatalf("row %d = %q, want %q", i, valCol.StrAt(i), want)
		}
	}
}

func TestNDJSONInput_DuplicateKeys_LastOneWins(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newCSVSession(t)
	path := writeFixture(t, t.TempDir(), "dup.ndjson", "{\"a\":1,\"b\":2,\"a\":99}\n")
	matched, code, err := s.EvalString(ctx, fmt.Sprintf(`open %s | where a == 99`, path))
	if err != nil || code != 0 || matched.RowCount() != 1 {
		t.Fatalf("where: code=%d err=%v tbl=%v", code, err, matched)
	}
	summed, code, err := s.EvalString(ctx, fmt.Sprintf(`open %s | agg sum_a=sum(a) by b`, path))
	if err != nil || code != 0 || summed.RowCount() != 1 {
		t.Fatalf("agg: code=%d err=%v", code, err)
	}
	if i := summed.FindCol("sum_a"); i < 0 || summed.Cols[i].I64[0] != 99 {
		t.Fatalf("sum_a columns = %+v", summed.Cols)
	}
}

func TestNDJSONInput_TrailingGarbageOnALine_Fails(t *testing.T) {
	s, _, _ := newCSVSession(t)
	path := writeFixture(t, t.TempDir(), "garb.ndjson", "{\"a\":1} GARBAGE\n")
	_, code, err := s.EvalString(context.Background(), fmt.Sprintf(`open %s | where a == 1`, path))
	if err == nil && code == 0 {
		t.Fatalf("the line was accepted")
	}
}

func TestNDJSONInput_NullAndEmptyString_AreSeparateGroups(t *testing.T) {
	s, _, _ := newCSVSession(t)
	path := writeFixture(t, t.TempDir(), "groups.ndjson", "{\"g\":null,\"v\":1}\n{\"g\":\"\",\"v\":2}\n")
	tbl, code, err := s.EvalString(context.Background(), fmt.Sprintf(`open %s | agg total=sum(v) by g`, path))
	if err != nil || code != 0 || tbl.RowCount() != 2 {
		t.Fatalf("code=%d err=%v tbl=%v", code, err, tbl)
	}
	group := &tbl.Cols[tbl.FindCol("g")]
	total := &tbl.Cols[tbl.FindCol("total")]
	sawNull, sawEmpty := false, false
	for i := 0; i < tbl.RowCount(); i++ {
		switch {
		case group.IsNull(i):
			sawNull = total.I64[i] == 1
		case group.StrAt(i) == "":
			sawEmpty = total.I64[i] == 2
		}
	}
	if !sawNull || !sawEmpty {
		t.Fatalf("null group ok=%v, empty group ok=%v", sawNull, sawEmpty)
	}
}

func TestReadAll_EmptyAndRegularFile_ReturnsTheContent(t *testing.T) {
	dir := t.TempDir()
	for name, want := range map[string]string{"empty.txt": "", "data.txt": "hello,world\n1,2\n"} {
		f, err := os.Open(writeFixture(t, dir, name, want))
		if err != nil {
			t.Fatal(err)
		}
		got, err := formats.ReadAllPrealloc(f)
		f.Close()
		if err != nil || string(got) != want {
			t.Errorf("%s: got %q err=%v", filepath.Base(name), got, err)
		}
	}
}

func TestJSONString_HighSurrogateWithoutItsPair_KeepsTheNextCharacter(t *testing.T) {
	raw := []byte(`"\uD800\u0041"`)
	got, next, ok := formats.ScanJSONStringFast(raw, 0, nil)
	if !ok || next != len(raw) || !bytes.Equal(got, []byte("\uFFFDA")) {
		t.Fatalf("got %q next=%d ok=%v", got, next, ok)
	}
}

func TestStreamedChunks_ReaderThatNeverProgresses_Fails(t *testing.T) {
	chunks := &streamedChunks{reader: zeroReadReader{}, size: minStreamChunkBytes}
	if _, err := chunks.next(nil); err == nil || err == io.EOF {
		t.Fatalf("err = %v, want a no-progress error", err)
	}
}

func TestOpenLTSV_RowWithoutAnyValue_IsSkipped(t *testing.T) {
	s, _, _ := newCSVSession(t)
	path := writeFixture(t, t.TempDir(), "bad.ltsv", "\t:empty_key\tempty_val:\n")
	tbl, err := s.openFileAsTable(path)
	if err != nil || tbl.RowCount() != 0 {
		t.Fatalf("err=%v tbl=%v", err, tbl)
	}
}
