package engine

import (
	"bytes"
	"context"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/corrupt952/tbdsh/internal/table"
)

func newTestPSPortsSession(stdout, stderr *bytes.Buffer) *Session {
	return NewSession(Options{
		Stdin:  strings.NewReader(""),
		Stdout: stdout,
		Stderr: stderr,
		Format: "table",
	})
}

func TestBuiltinPS(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("unsupported platform for builtinPS test")
	}
	var out, errBuf bytes.Buffer
	s := newTestPSPortsSession(&out, &errBuf)

	tbl, code := s.builtinPS(context.Background(), nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("builtinPS exited %d: %s", code, errBuf.String())
	}
	if tbl == nil || tbl.RowCount() == 0 {
		t.Fatal("expected non-empty process table")
	}

	rssIdx := tbl.FindCol("rss_bytes")
	vmsIdx := tbl.FindCol("vms_bytes")
	elapsedIdx := tbl.FindCol("elapsed")
	pidIdx := tbl.FindCol("pid")
	if rssIdx < 0 || vmsIdx < 0 || elapsedIdx < 0 || pidIdx < 0 {
		t.Fatalf("missing expected columns in ps table")
	}
	if tbl.Cols[rssIdx].Unit != table.UnitBytes {
		t.Fatalf("expected UnitBytes on rss_bytes, got %v", tbl.Cols[rssIdx].Unit)
	}
	if tbl.Cols[vmsIdx].Unit != table.UnitBytes {
		t.Fatalf("expected UnitBytes on vms_bytes, got %v", tbl.Cols[vmsIdx].Unit)
	}
	if tbl.Cols[elapsedIdx].Unit != table.UnitDuration {
		t.Fatalf("expected UnitDuration on elapsed, got %v", tbl.Cols[elapsedIdx].Unit)
	}

	myPID := int64(os.Getpid())
	found := false
	for r := 0; r < tbl.RowCount(); r++ {
		if tbl.Cols[pidIdx].I64[r] == myPID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected self PID %d in builtinPS output", myPID)
	}
}

func TestBuiltinPSWatch(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("unsupported platform for builtinPS watch test")
	}
	var out, errBuf bytes.Buffer
	s := newTestPSPortsSession(&out, &errBuf)

	tbl, code := s.builtinPS(context.Background(), []string{"--watch=20ms", "--count=2"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("builtinPS --watch exited %d: %s", code, errBuf.String())
	}
	if tbl != nil {
		t.Fatal("expected nil table when streaming --watch output directly")
	}
	got := out.String()
	if !strings.Contains(got, "[frame 1]") || !strings.Contains(got, "[frame 2]") {
		t.Fatalf("expected 2 streamed frames, got:\n%s", got)
	}
}

func TestBuiltinPorts(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("unsupported platform for builtinPorts test")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen failed: %v", err)
	}
	defer ln.Close()
	wantPort := int64(ln.Addr().(*net.TCPAddr).Port)
	myPID := int64(os.Getpid())

	var out, errBuf bytes.Buffer
	s := newTestPSPortsSession(&out, &errBuf)

	tbl, code := s.builtinPorts(context.Background(), []string{"--tcp"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("builtinPorts exited %d: %s", code, errBuf.String())
	}
	if tbl == nil || tbl.RowCount() == 0 {
		t.Fatal("expected non-empty ports table")
	}
	protoIdx := tbl.FindCol("proto")
	portIdx := tbl.FindCol("local_port")
	pidIdx := tbl.FindCol("pid")

	found := false
	for r := 0; r < tbl.RowCount(); r++ {
		proto := tbl.Cols[protoIdx].CellRawString(r)
		if !strings.HasPrefix(proto, "tcp") {
			t.Fatalf("expected only tcp rows with --tcp, got %q", proto)
		}
		if tbl.Cols[portIdx].I64[r] == wantPort && tbl.Cols[pidIdx].I64[r] == myPID {
			found = true
		}
	}
	if !found {
		t.Fatalf("did not find listener port %d (pid %d) in builtinPorts --tcp output", wantPort, myPID)
	}
}

func TestBuiltinWatch(t *testing.T) {
	var out, errBuf bytes.Buffer
	s := newTestPSPortsSession(&out, &errBuf)

	code := s.builtinWatch(context.Background(), []string{"--count", "2", "-n", "20ms", "echo", "hello_watch"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("builtinWatch exited %d: %s", code, errBuf.String())
	}
	got := out.String()
	if !strings.Contains(got, "[frame 1]") || !strings.Contains(got, "[frame 2]") {
		t.Fatalf("expected 2 frames in watch output, got:\n%s", got)
	}
	if strings.Count(got, "hello_watch") < 2 {
		t.Fatalf("expected pipeline output in both frames, got:\n%s", got)
	}
}

func TestBuiltinWatchDiffAndReadOnly(t *testing.T) {
	var out, errBuf bytes.Buffer
	s := newTestPSPortsSession(&out, &errBuf)
	s.vars["c"] = "0"

	s.readOnlyDepth = 1
	code := s.builtinWatch(context.Background(), []string{"-n", "20ms", "--count", "2", "echo", "ro_ok"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("builtinWatch in readOnly mode exited %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "ro_ok") {
		t.Fatalf("expected ro_ok output, got:\n%s", out.String())
	}
	s.readOnlyDepth = 0

	diffOut := formatWatchDiff([]string{"same", "old"}, []string{"same", "new", "added"}, false)
	lines := strings.Split(strings.TrimSuffix(diffOut, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 diff lines, got %d: %q", len(lines), diffOut)
	}
	if lines[0] != "same" || lines[1] != "* new" || lines[2] != "* added" {
		t.Fatalf("unexpected diff output: %#v", lines)
	}
}

func TestBuiltinWatchContextCancel(t *testing.T) {
	var out, errBuf bytes.Buffer
	s := newTestPSPortsSession(&out, &errBuf)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Millisecond)
	defer cancel()

	code := s.builtinWatch(context.Background(), []string{"--count", "1", "-n", "10ms", "echo", "warmup"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("warmup watch failed: %d", code)
	}
	out.Reset()
	code = s.builtinWatch(ctx, []string{"-n", "5s", "echo", "tick"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected clean exit 0 on ctx cancel, got %d", code)
	}
}
