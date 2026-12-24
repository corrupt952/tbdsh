//go:build unix

package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type gatedOutput struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	opens  map[string]string
	folder string
}

func (g *gatedOutput) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.buf.Write(p)
	for text, gate := range g.opens {
		if strings.Contains(g.buf.String(), text) {
			_ = os.WriteFile(filepath.Join(g.folder, gate), nil, 0o644)
		}
	}
	return len(p), nil
}

func (g *gatedOutput) String() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.buf.String()
}

type gatedRun struct {
	result  Result
	session *Session
	stdout  string
	stderr  string
}

func runGated(t *testing.T, script, pipeline string, interactive bool, opens map[string]string) gatedRun {
	t.Helper()
	dir := t.TempDir()
	writeFixture(t, dir, "producer", "gate() { while [ ! -e $1 ]; do sleep 0.01; done; }\n"+script)
	out, errOut := &gatedOutput{opens: opens, folder: dir}, &gatedOutput{opens: opens, folder: dir}
	s := NewSession(Options{Stdin: strings.NewReader(""), Stdout: out, Stderr: errOut, Interactive: interactive})
	s.cwd = dir
	ctx, cancel := context.WithTimeout(context.Background(), hangGuard)
	defer cancel()
	res := s.Exec(ctx, "sh producer | "+pipeline)
	if ctx.Err() != nil {
		t.Fatalf("%s: nothing arrived before the producer ended; stdout=%q stderr=%q", pipeline, out.String(), errOut.String())
	}
	return gatedRun{result: res, session: s, stdout: out.String(), stderr: errOut.String()}
}

func TestGrep_ProducerStillRunning_PassesOnEachMatchingLine(t *testing.T) {
	const script = "echo first; echo other; gate seen; echo last first"
	cases := []struct{ pipeline, want string }{
		{"grep first", "first\nlast first\n"},
		{"grep -v other", "first\nlast first\n"},
		{"grep -n first", "1:first\n3:last first\n"},
		{"grep first | cat", "first\nlast first\n"},
		{"grep first | grep -v zzz", "first\nlast first\n"},
		{"cat | grep first | cat | grep first", "first\nlast first\n"},
	}
	for _, tc := range cases {
		for _, interactive := range []bool{false, true} {
			got := runGated(t, script, tc.pipeline, interactive, map[string]string{"first": "seen"})
			if got.stdout != tc.want || got.result.ExitCode != 0 || got.result.Err != nil {
				t.Errorf("%s: stdout=%q code=%d err=%v, want %q", tc.pipeline, got.stdout, got.result.ExitCode, got.result.Err, tc.want)
			}
		}
	}
}

func TestGrep_BehindAnEndlessProducer_StopsWithItsReader(t *testing.T) {
	for _, line := range []string{
		"yes | grep y | head -n 2",
		"yes | grep --max 2 y",
		"yes | grep y | grep --max 2 y | cat",
		"sh -c 'echo y; echo y; exec sleep 600' | grep --max 2 y",
	} {
		if _, out := runEndlessProducer(t, line); out != "y\ny\n" {
			t.Errorf("%s: output = %q", line, out)
		}
	}
	if res, _ := runEndlessProducer(t, "yes | grep y | take 3"); res.Table == nil || res.Table.RowCount() != 3 {
		t.Errorf("take behind grep returned %v", res.Table)
	}
}

func TestGrep_BehindACommand_KeepsItsStatusAndRedirects(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		line, stdout string
		code         int
	}{
		{"printf 'a\\nb\\n' | grep a", "a\n", 0},
		{"printf 'a\\nb\\n' | grep z", "", 1},
		{"sh -c 'echo a; exit 3' | grep a", "a\n", 0},
		{"printf 'a\\nb\\n' | grep a > out.txt; cat out.txt", "a\n", 0},
		{"printf 'a\\nb\\n' | grep '('", "", 2},
		{"printf 'a\\nb\\nc\\n' | grep -A1 b | cat", "b\nc\n", 0},
		{"let x = printf 'a\\nb\\n' | grep b; echo \"[$x]\"", "[b]\n", 0},
	}
	for _, tc := range cases {
		if got := runLine(dir, tc.line); got.stdout != tc.stdout || got.code != tc.code {
			t.Errorf("%s: stdout=%q code=%d (%s), want %q %d", tc.line, got.stdout, got.code, got.message(), tc.stdout, tc.code)
		}
	}
}

func TestGrep_InABackgroundPipeline_IsKilledWithItsJob(t *testing.T) {
	got := runLine(t.TempDir(), "sh -c 'echo a; exec sleep 600' | grep a > out.txt &; kill %1; wait %1; echo $?")
	if !strings.HasSuffix(got.stdout, "143\n") {
		t.Errorf("stdout=%q (%s)", got.stdout, got.message())
	}
}

func TestRowStages_ProducerStillRunning_ShowRowsAndKeepThem(t *testing.T) {
	const script = `echo '{"id":1,"status":200}'; echo '{"id":2,"status":500}'
gate seen; echo '{"id":3,"status":503,"extra":"x"}'; echo '{"id":4,"status":200}'`
	cases := []struct {
		pipeline, seen string
		ids            []string
	}{
		{"from-json | where status >= 500", "500", []string{"2", "3"}},
		{"from-json | where status >= 500 | select id", " 2\n", []string{"2", "3"}},
		{"from-json | derive bad = status >= 500 | drop status", "true", []string{"1", "2", "3", "4"}},
		{"from-json | skip 1 | take 2", "500", []string{"2", "3"}},
		{"from-json | grep 50", "500", []string{"2", "3"}},
		{`parse '"id":(?P<id>\d+)'`, "2", []string{"1", "2", "3", "4"}},
	}
	for _, tc := range cases {
		got := runGated(t, script, tc.pipeline, true, map[string]string{tc.seen: "seen"})
		if got.result.Err != nil || got.result.ExitCode != 0 {
			t.Errorf("%s: code=%d err=%v", tc.pipeline, got.result.ExitCode, got.result.Err)
		}
		if ids := columnStrings(got.session.LastTable(), "id"); !reflect.DeepEqual(ids, tc.ids) {
			t.Errorf("%s: kept ids %q, want %q (stdout=%q)", tc.pipeline, ids, tc.ids, got.stdout)
		}
	}
}

func TestRowStages_WritingJSON_FlowWhileTheProducerRuns(t *testing.T) {
	got := runGated(t, `echo '{"id":1}'; gate seen; echo '{"id":2}'`, "from-json | where id > 0 | to-json", true, map[string]string{"1": "seen"})
	if got.stdout != "{\"id\":1}\n{\"id\":2}\n" {
		t.Errorf("stdout = %q", got.stdout)
	}
}

func TestRowStages_ColumnNotSeenYet_WaitForARowThatHasIt(t *testing.T) {
	got := runGated(t, `echo '{"id":1}'; gate told; echo '{"id":2}'; echo '{"id":3,"error":"boom"}'`,
		"from-json | where error is not null", true, map[string]string{"waiting": "told"})
	if ids := columnStrings(got.result.Table, "id"); got.result.Err != nil || !reflect.DeepEqual(ids, []string{"3"}) {
		t.Errorf("ids=%q err=%v stdout=%q", ids, got.result.Err, got.stdout)
	}
	got = runGated(t, `echo '{"id":1}'; gate told; echo '{"id":2}'`,
		"from-json | where nope == 1", true, map[string]string{"waiting": "told"})
	if got.result.Err == nil || got.result.ExitCode != 1 {
		t.Errorf("a column that never came: code=%d err=%v", got.result.ExitCode, got.result.Err)
	}
}

func TestRowStages_IndentedJSONArrivingSlowly_IsReadWhole(t *testing.T) {
	got := runGated(t, `echo '{'; sleep 0.3; echo '"id": 7'; echo '}'`, "from-json | where id == 7", true, nil)
	if ids := columnStrings(got.result.Table, "id"); got.result.Err != nil || !reflect.DeepEqual(ids, []string{"7"}) {
		t.Errorf("ids=%q err=%v", ids, got.result.Err)
	}
}

func TestRowStages_TakeSatisfied_EndsTheProducer(t *testing.T) {
	got := runGated(t, "echo a; echo b; exec sleep 600", "where line != 'a' | take 1", true, nil)
	if lines := columnStrings(got.result.Table, "line"); !reflect.DeepEqual(lines, []string{"b"}) {
		t.Errorf("lines=%q err=%v", lines, got.result.Err)
	}
}

func TestRowStages_InterruptedProducer_KeepsTheShownRows(t *testing.T) {
	got := runGated(t, "echo a; gate seen; kill -INT $$", "where line == 'a'", true, map[string]string{"a": "seen"})
	if lines := columnStrings(got.session.LastTable(), "line"); got.result.ExitCode != exitInterrupted || !reflect.DeepEqual(lines, []string{"a"}) {
		t.Errorf("code=%d lines=%q", got.result.ExitCode, lines)
	}
}
