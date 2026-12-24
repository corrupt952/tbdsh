package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

func evalCSV(t *testing.T, s *Session, src string) string {
	t.Helper()
	tbl, _, err := s.EvalString(context.Background(), src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	if tbl == nil {
		return ""
	}
	var out bytes.Buffer
	if err := tbl.PrintFormatted(&out, 0, "csv", false, true); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestResults_EarlierResult_IsReachableByNumber(t *testing.T) {
	s := NewSession(Options{DescribeCommand: strings.ToUpper})
	evalCSV(t, s, `echo one | lines`)
	evalCSV(t, s, `echo two | lines`)
	if got := evalCSV(t, s, `$_1`); !strings.Contains(got, "one") {
		t.Fatalf("$_1 = %q", got)
	}
	if got := evalCSV(t, s, `$_`); !strings.Contains(got, "one") {
		t.Fatalf("$_ after showing $_1 = %q", got)
	}
	list := evalCSV(t, s, `results`)
	if strings.Count(list, "\n") != 3 || !strings.Contains(list, "ECHO TWO | LINES") {
		t.Fatalf("showing a kept result or the list added an entry: %q", list)
	}
	if got := evalCSV(t, s, `$_`); !strings.Contains(got, "one") {
		t.Fatalf("results replaced $_: %q", got)
	}
}

func TestResults_NamedResult_SurvivesClear(t *testing.T) {
	s := NewSession(Options{})
	evalCSV(t, s, `echo one | lines`)
	evalCSV(t, s, `let kept = $_1`)
	evalCSV(t, s, `results clear`)
	if got := evalCSV(t, s, `$kept`); !strings.Contains(got, "one") {
		t.Fatalf("$kept = %q", got)
	}
	for _, src := range []string{`$_1`, `$_99`} {
		if _, _, err := s.EvalString(context.Background(), src); err == nil || !strings.Contains(err.Error(), "kept") {
			t.Fatalf("%s: err=%v", src, err)
		}
	}
}

func TestResults_NamedLikeANumber_UserVariableWins(t *testing.T) {
	s := NewSession(Options{})
	evalCSV(t, s, `echo one | lines`)
	evalCSV(t, s, `let _1 = echo mine | lines`)
	if got := evalCSV(t, s, `$_1`); !strings.Contains(got, "mine") {
		t.Fatalf("$_1 = %q", got)
	}
}

func TestKeptResults_Limits_DropOldestButNeverNewest(t *testing.T) {
	line := func(n int) *table.Table { return formats.TableFromLines(bytes.Repeat([]byte("x"), n)) }
	var kept keptResults
	for i := 0; i < maxKeptResults+5; i++ {
		kept.record("", line(1), 1<<20)
	}
	if len(kept.entries) != maxKeptResults || kept.entries[0].id != 6 {
		t.Fatalf("entries=%d first=%d", len(kept.entries), kept.entries[0].id)
	}
	snapshot := kept
	kept.record("", line(2<<20), 1<<20)
	if len(kept.entries) != 1 || kept.entries[0].id != maxKeptResults+6 {
		t.Fatalf("an oversized newest result left %d entries", len(kept.entries))
	}
	if len(snapshot.entries) != maxKeptResults {
		t.Fatal("recording changed an earlier snapshot")
	}
}

func TestResults_CommandSubstitution_DoesNotChangeParent(t *testing.T) {
	s := NewSession(Options{})
	evalCSV(t, s, `echo one | lines`)
	evalCSV(t, s, `echo $(results clear)`)
	if got := evalCSV(t, s, `$_1`); !strings.Contains(got, "one") {
		t.Fatalf("$_1 = %q", got)
	}
}

func TestKeep_ExternalOutput_IsShownKeptAndCleaned(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out})
	res := s.Exec(context.Background(), `sh -c 'printf "\033[31mred\033[0m\n10%%\r100%%\n"; exit 3' | keep`)
	if res.Err != nil || (canRunProcessGroups && res.ExitCode != 3) {
		t.Fatalf("code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "\x1b[31mred\x1b[0m\n10%\r100%\n" {
		t.Fatalf("screen = %q", out.String())
	}
	if got := evalCSV(t, s, `$_`); got != "line\nred\n100%\n" {
		t.Fatalf("$_ = %q", got)
	}
}

func TestKeep_Interrupted_KeepsWhatArrived(t *testing.T) {
	if !canRunProcessGroups {
		t.Skip("needs process groups")
	}
	s := NewSession(Options{Stdout: &bytes.Buffer{}})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	s.Exec(ctx, `sh -c 'echo first; exec sleep 30' | keep`)
	if got := evalCSV(t, s, `$_`); got != "line\nfirst\n" {
		t.Fatalf("$_ = %q", got)
	}
}

func TestKeep_LongOutput_KeepsNewestWholeLines(t *testing.T) {
	kept := &keptOutput{screen: &bytes.Buffer{}, limit: 10}
	for _, line := range []string{"aaaa\n", "bbbb\n", "cccc\n", "dddd\n", "eeee\n"} {
		if _, err := kept.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	tbl := kept.finish()
	if tbl.RowCount() != 2 || tbl.Cols[0].StrAt(0) != "dddd" {
		t.Fatalf("rows=%d first=%q", tbl.RowCount(), tbl.Cols[0].StrAt(0))
	}
}

func TestResults_ChildProcess_DoesNotReceiveThem(t *testing.T) {
	s := NewSession(Options{})
	evalCSV(t, s, `echo hidden-value | lines`)
	if got := evalCSV(t, s, `sh -c 'env' | lines | where line contains "hidden-value"`); strings.Contains(got, "hidden") {
		t.Fatalf("child environment = %q", got)
	}
}
