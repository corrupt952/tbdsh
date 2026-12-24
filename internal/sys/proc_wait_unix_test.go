//go:build unix

package sys

import (
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func TestWaitProcStatus_ExitAndSignal_AreDecoded(t *testing.T) {
	cases := []struct {
		script string
		want   ProcWaitResult
	}{
		{"exit 0", ProcWaitResult{Exited: true}},
		{"exit 3", ProcWaitResult{Exited: true, ExitCode: 3}},
		{"exit 255", ProcWaitResult{Exited: true, ExitCode: 255}},
		{"kill -KILL $$", ProcWaitResult{Signaled: true, Signal: unix.SIGKILL}},
		{"kill -TERM $$", ProcWaitResult{Signaled: true, Signal: unix.SIGTERM}},
	}
	for _, tc := range cases {
		h, err := StartProc(ProcSpec{Path: "/bin/sh", Args: []string{"/bin/sh", "-c", tc.script}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := WaitProcStatus(h.PID, 0)
		tc.want.PID = h.PID
		if err != nil || got != tc.want {
			t.Errorf("%q: status = %+v, %v, want %+v", tc.script, got, err, tc.want)
		}
		if h.PGID != h.PID {
			t.Errorf("%q: process group %d, want its own %d", tc.script, h.PGID, h.PID)
		}
	}
}

func TestDecodeDarwinWaitStatus_RawValues_AreDecoded(t *testing.T) {
	cases := map[uint32]ProcWaitResult{
		0x0000:                         {Exited: true},
		0x0700:                         {Exited: true, ExitCode: 7},
		0x000b:                         {Signaled: true, Signal: unix.SIGSEGV},
		0x008b:                         {Signaled: true, Signal: unix.SIGSEGV},
		uint32(unix.SIGTSTP)<<8 | 0x7f: {Stopped: true, StopSig: unix.SIGTSTP},
		0x137f:                         {Continued: true},
	}
	for raw, want := range cases {
		want.PID = 42
		if got := decodeDarwinWaitStatus(42, raw); got != want {
			t.Errorf("decode(%#x) = %+v, want %+v", raw, got, want)
		}
	}
}

func TestStartProc_Failures_ReturnErrors(t *testing.T) {
	if _, err := StartProc(ProcSpec{}); err == nil {
		t.Error("empty path was accepted")
	}
	if _, err := StartProc(ProcSpec{Path: "/nonexistent/tbdsh"}); !os.IsNotExist(err) {
		t.Errorf("missing executable: err = %v", err)
	}
	if err := SendSignal(0, unix.SIGTERM); err == nil {
		t.Error("process group 0 was accepted")
	}
	var h *ProcHandle
	if err := h.RestoreTerminal(); err != nil {
		t.Errorf("nil handle: %v", err)
	}
	if _, err := WaitProcStatus(1, unix.WNOHANG); err == nil {
		t.Error("waiting for a process that is not a child succeeded")
	}
}
