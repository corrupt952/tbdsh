//go:build unix

package sys

import (
	"os"
	"os/signal"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestProcJobControl(t *testing.T) {
	h, err := StartProc(ProcSpec{
		Path: "/bin/sh",
		Args: []string{"-c", "sleep 30"},
	})
	if err != nil {
		t.Fatalf("StartProc failed: %v", err)
	}
	if h.PID <= 0 || h.PGID <= 0 {
		t.Fatalf("invalid pid/pgid: %+v", h)
	}

	time.Sleep(50 * time.Millisecond)

	if err := SendSignal(h.PGID, unix.SIGSTOP); err != nil {
		t.Fatalf("SIGSTOP failed: %v", err)
	}
	res, err := WaitProcStatus(h.PID, unix.WUNTRACED)
	if err != nil {
		t.Fatalf("WaitProcStatus after SIGSTOP failed: %v", err)
	}
	if !res.Stopped {
		t.Fatalf("expected Stopped=true after SIGSTOP, got %+v", res)
	}

	if err := SendSignal(h.PGID, unix.SIGCONT); err != nil {
		t.Fatalf("SIGCONT failed: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	res, err = WaitProcStatus(h.PID, unix.WNOHANG|unix.WUNTRACED)
	if err != nil {
		t.Fatalf("WaitProcStatus(WNOHANG) after SIGCONT failed: %v", err)
	}
	if res.Exited || res.Signaled || res.Stopped {
		t.Fatalf("expected running after SIGCONT, got %+v", res)
	}

	if err := SendSignal(h.PGID, unix.SIGSTOP); err != nil {
		t.Fatalf("second SIGSTOP failed: %v", err)
	}
	res, err = WaitProcStatus(h.PID, unix.WUNTRACED)
	if err != nil || !res.Stopped {
		t.Fatalf("expected stopped again, err=%v res=%+v", err, res)
	}

	if err := SendSignal(h.PGID, unix.SIGTERM); err != nil {
		t.Fatalf("SIGTERM failed: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		res, err = WaitProcStatus(h.PID, unix.WNOHANG)
		if err != nil {
			t.Fatalf("WaitProcStatus after SIGTERM failed: %v", err)
		}
		if res.PID != 0 && (res.Signaled || res.Exited) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("process did not terminate after SIGTERM: last=%+v", res)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestGiveTerminalSafety(t *testing.T) {
	if err := GiveTerminal(-1, 1); err == nil {
		t.Fatal("expected error for negative tty fd")
	}
	if err := GiveTerminal(0, 0); err == nil {
		t.Fatal("expected error for non-positive pgid")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = GiveTerminal(int(r.Fd()), unix.Getpgrp())
			}
		}()
	}
	wg.Wait()

	if signal.Ignored(unix.SIGTTOU) || signal.Ignored(unix.SIGTTIN) {
		t.Fatalf("SIGTTOU or SIGTTIN must not be left SIG_IGN after GiveTerminal")
	}
}
