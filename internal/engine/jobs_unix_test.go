//go:build unix

package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStoppedForegroundJobJobsAndFg(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	doneFile := filepath.Join(dir, "child.done")

	s, out, errBuf := newTestSession(t)
	ctx := context.Background()

	script := "echo $$ > " + pidFile + "; sleep 0.3; echo ok > " + doneFile + "; exit 5"
	fgDone := make(chan int, 1)
	go func() {
		res := s.evalScript(ctx, "sh -c '"+script+"'", stdio{in: strings.NewReader(""), out: out, err: errBuf})
		if res.err != nil {
			t.Errorf("foreground exec error: %v", res.err)
		}
		fgDone <- res.code
	}()

	var pid int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(pidFile)
		if err == nil && strings.TrimSpace(string(data)) != "" {
			var p int
			for _, ch := range strings.TrimSpace(string(data)) {
				p = p*10 + int(ch-'0')
			}
			pid = p
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("timed out waiting for child pid file")
	}

	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatalf("SIGSTOP child %d failed: %v", pid, err)
	}

	var stopCode int
	select {
	case stopCode = <-fgDone:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatal("foreground exec did not return after SIGSTOP")
	}
	if stopCode != 128+int(syscall.SIGSTOP) {
		t.Fatalf("expected stop exit code %d, got %d", 128+int(syscall.SIGSTOP), stopCode)
	}

	var jobsOut bytes.Buffer
	s.builtinJobs(&jobsOut)
	if !strings.Contains(jobsOut.String(), "Stopped") {
		t.Fatalf("expected Stopped job in jobs output, got %q", jobsOut.String())
	}

	resCh := make(chan int, 1)
	go func() {
		resCh <- s.builtinFg(nil, out, errBuf)
	}()

	select {
	case code := <-resCh:
		if code != 5 {
			t.Fatalf("expected fg exit code 5, got %d (stderr=%s)", code, errBuf.String())
		}
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatal("builtinFg deadlocked on SIGSTOP-stopped foreground job")
	}

	if _, err := os.Stat(doneFile); err != nil {
		t.Fatalf("expected child to finish and create %s: %v", doneFile, err)
	}
}
