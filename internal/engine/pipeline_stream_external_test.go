package engine

import (
	"bytes"
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

const hangGuard = 30 * time.Second

func runEndlessProducer(t *testing.T, line string) (Result, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX system")
	}
	var out, errBuf bytes.Buffer
	s := NewSession(Options{Stdout: &out, Stderr: &errBuf})
	ctx, cancel := context.WithTimeout(context.Background(), hangGuard)
	defer cancel()
	res := s.Exec(ctx, line)
	if ctx.Err() != nil || res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("%s: code=%d err=%v ctx=%v stderr=%q", line, res.ExitCode, res.Err, ctx.Err(), errBuf.String())
	}
	return res, out.String()
}

func TestPipeline_EndlessProducerIntoHead_Stops(t *testing.T) {
	_, out := runEndlessProducer(t, "yes | head -n 3")
	if got := strings.Fields(out); len(got) != 3 || got[0] != "y" || got[2] != "y" {
		t.Fatalf("output = %q", out)
	}
}

func TestPipeline_EndlessProducerIntoTake_Stops(t *testing.T) {
	for _, line := range []string{"yes | take 3", "yes | lines | take 3"} {
		res, _ := runEndlessProducer(t, line)
		if res.Table == nil || res.Table.RowCount() != 3 || res.Table.Cols[0].StrAt(0) != "y" {
			t.Fatalf("%s: tbl=%v", line, res.Table)
		}
	}
}

func TestEach_ContextCancelled_StopsTheRunningCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX system")
	}
	var out, errBuf bytes.Buffer
	s := NewSession(Options{Stdout: &out, Stderr: &errBuf})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	res := s.Exec(ctx, "seq 1 5 | lines | each { sleep 600 }")
	if res.ExitCode == 0 && res.Err == nil {
		t.Fatalf("a cancelled pipeline reported success")
	}
}
