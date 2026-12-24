package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

type watchRecord struct {
	Event string `json:"_event"`
	Frame int    `json:"_frame"`
	Line  string `json:"line"`
}

func watchRecords(t *testing.T, output string) []watchRecord {
	t.Helper()
	var records []watchRecord
	for _, line := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		var record watchRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("not a record: %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

func TestWatch_ExitInsideTheCommand_KeepsTheShellRunning(t *testing.T) {
	for _, command := range []string{"exit 5", "return 5"} {
		run := runLine(t.TempDir(), "watch -n 10ms --count 2 '"+command+"'; echo after")
		if !strings.HasSuffix(run.stdout, "after\n") || strings.Count(run.stdout, "frame") != 2 || run.code != 0 {
			t.Errorf("%s: code=%d stdout=%q", command, run.code, run.stdout)
		}
	}
}

func TestWatch_FlagWithoutItsMode_IsRejected(t *testing.T) {
	for _, line := range []string{
		"watch --count 1 --key a echo a",
		"watch --count 1 --key a --stream echo a",
		"watch --count 1 --diff --stream echo a",
		"watch --count 1 --diff --diff-events echo a",
	} {
		if run := runLine(t.TempDir(), line); run.code == 0 || run.stdout != "" {
			t.Errorf("%s: code=%d stdout=%q", line, run.code, run.stdout)
		}
	}
}

func TestWatch_Diff_MarksOnlyChangedLines(t *testing.T) {
	dir := t.TempDir()
	run := runLine(dir, "watch -n 10ms --count 2 --diff 'echo same; echo x >> log; cat log'")
	frames := strings.Split(run.stdout, "--- Every")
	if len(frames) != 3 {
		t.Fatalf("stdout=%q", run.stdout)
	}
	if strings.Contains(frames[1], "* ") {
		t.Errorf("first frame is marked: %q", frames[1])
	}
	if !strings.Contains(frames[2], "\nsame\n") || !strings.Contains(frames[2], "* ") {
		t.Errorf("second frame = %q", frames[2])
	}
}

func TestWatch_FailingCommand_ShowsTheErrorEachFrame(t *testing.T) {
	run := runLine(t.TempDir(), "watch -n 10ms --count 2 'open missing'")
	if run.code != 0 || strings.Count(run.stdout, "error: ") != 2 {
		t.Fatalf("code=%d stdout=%q", run.code, run.stdout)
	}
}

func TestWatch_DiffEventsWithoutKey_ReportsAddedAndRemovedLines(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "next.txt", "b\nc\n")
	writeFixture(t, dir, "now.txt", "a\nb\n")
	run := runLine(dir, "watch -n 10ms --count 2 --diff-events 'cat now.txt; cat next.txt > now.txt'")
	var got []string
	for _, r := range watchRecords(t, run.stdout) {
		got = append(got, r.Event+" "+r.Line)
	}
	want := []string{"init a", "init b", "added c", "removed a"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events = %q, want %q (stderr %q)", got, want, run.stderr)
	}
}

func TestWatch_KeyedDifferWithRepeatedKeys_ReportsEveryRow(t *testing.T) {
	row := func(key, signature string) watchRow {
		return watchRow{key: key, signature: signature, values: map[string]interface{}{"v": signature}}
	}
	diff := watchRequest{diffEvents: true, keyColumn: "k"}.differ()
	names := func(events []watchEvent) []string {
		var out []string
		for _, e := range events {
			out = append(out, e.name+" "+e.values["v"].(string))
		}
		return out
	}
	if got, want := names(diff([]watchRow{row("x", "1"), row("x", "2")})), []string{"init 1", "init 2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first frame = %q, want %q", got, want)
	}
	if got, want := names(diff([]watchRow{row("x", "9"), row("x", "2")})), []string{"changed 9"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("second frame = %q, want %q", got, want)
	}
	if got, want := names(diff([]watchRow{row("x", "9")})), []string{"removed 2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("third frame = %q, want %q", got, want)
	}
}

func TestWatch_BlockSyntax_RunsTheBlock(t *testing.T) {
	var out, errBuf bytes.Buffer
	s := newLineSession(t.TempDir(), &out, &errBuf)
	code := s.builtinWatch(context.Background(), []string{"-n", "15ms", "--count", "2", "{", "echo", "block_ok", "}"}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "block_ok") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestWatch_StreamIntoAPipeline_KeepsFrameAndTableColumns(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "p.csv", "pid,name\n1,init\n2,sh\n")
	run := runLine(dir, `watch --stream --count 2 -n 15ms "open p.csv" | from-json | where _frame == 2`)
	if run.code != 0 || run.table == nil || run.table.RowCount() != 2 {
		t.Fatalf("code=%d err=%v tbl=%v", run.code, run.err, run.table)
	}
	for _, column := range []string{"_frame", "_ts", "pid"} {
		if run.table.FindCol(column) < 0 {
			t.Errorf("no %s column in %q", column, tableColumnNames(run.table))
		}
	}
}

func TestWatch_DiffEventsByKey_ReportsChangedAddedAndRemovedRows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	writeFixture(t, dir, "now.csv", "id,val\na,1\nb,2\n")
	writeFixture(t, dir, "two.csv", "id,val\na,1\nb,99\nc,3\n")
	writeFixture(t, dir, "three.csv", "id,val\na,1\nc,3\n")
	writeFixture(t, dir, "gen.sh", "cat now.csv\ncat two.csv > now.csv\ncat three.csv > two.csv\n")
	run := runLine(dir, `watch --diff-events --key id --count 3 -n 15ms "sh gen.sh | from-csv" | from-json`)
	if run.code != 0 || run.table == nil || run.table.RowCount() != 5 {
		t.Fatalf("code=%d err=%v tbl=%v stderr=%q", run.code, run.err, run.table, run.stderr)
	}
	var got []string
	events, ids := columnStrings(run.table, "_event"), columnStrings(run.table, "id")
	for i := range events {
		got = append(got, events[i]+":"+ids[i])
	}
	want := []string{"init:a", "init:b", "changed:b", "added:c", "removed:b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

type cancelOnWrite struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (c *cancelOnWrite) Write(p []byte) (int, error) {
	c.cancel()
	return c.Buffer.Write(p)
}

func TestWatch_CancelledDuringTheInterval_ReturnsAtOnce(t *testing.T) {
	for _, mode := range []string{"--diff", "--stream"} {
		ctx, cancel := context.WithCancel(context.Background())
		out := &cancelOnWrite{cancel: cancel}
		var stderr bytes.Buffer
		s := newLineSession(t.TempDir(), &bytes.Buffer{}, &stderr)
		if code := s.builtinWatch(ctx, []string{mode, "-n", "1h", "echo", "tick"}, out, &stderr); code != 0 {
			t.Errorf("%s: code=%d stderr=%q", mode, code, stderr.String())
		}
		if !strings.Contains(out.String(), "tick") {
			t.Errorf("%s: output=%q", mode, out.String())
		}
	}
}
