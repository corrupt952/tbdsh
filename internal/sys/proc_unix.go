//go:build unix

package sys

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

type ProcHandle struct {
	PID      int
	PGID     int
	cmd      *exec.Cmd
	ttyFD    int
	prevPGID int
	hasTTY   bool
	mu       sync.Mutex
}

func StartProc(spec ProcSpec) (*ProcHandle, error) {
	if spec.Path == "" {
		return nil, errors.New("sys: empty executable path")
	}

	args := spec.Args
	if len(args) > 0 && args[0] == spec.Path {
		args = args[1:]
	}
	cmd := exec.Command(spec.Path, args...)
	cmd.Dir = spec.Dir
	if spec.Env != nil {
		cmd.Env = spec.Env
	}
	cmd.Stdin = spec.Stdin
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
		Pgid:    spec.Pgid,
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	pid := cmd.Process.Pid
	pgid, err := unix.Getpgid(pid)
	if err != nil {
		pgid = pid
	}

	h := &ProcHandle{
		PID:  pid,
		PGID: pgid,
		cmd:  cmd,
	}

	if spec.ForegroundTTY {
		if ttyFD, curPGID, ok := findControllingTTYFD(spec.Stdin, spec.Stdout, spec.Stderr); ok {
			h.ttyFD = ttyFD
			h.prevPGID = curPGID
			h.hasTTY = true
			_ = GiveTerminal(ttyFD, pgid)
		}
	}

	return h, nil
}

func (h *ProcHandle) RestoreTerminal() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	hasTTY := h.hasTTY
	ttyFD := h.ttyFD
	prevPGID := h.prevPGID
	h.mu.Unlock()
	if !hasTTY {
		return nil
	}
	return GiveTerminal(ttyFD, prevPGID)
}

func WaitProcStatus(pid int, flags int) (ProcWaitResult, error) {
	var ws unix.WaitStatus
	var rusage unix.Rusage
	for {
		wpid, err := unix.Wait4(pid, &ws, flags, &rusage)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return ProcWaitResult{}, err
		}
		if wpid == 0 {
			return ProcWaitResult{}, nil
		}
		return decodeWaitStatus(wpid, ws), nil
	}
}

const (
	darwinStatusExited    = 0
	darwinStatusStopped   = 0x7f
	darwinStopCodeResumed = 0x13
)

func decodeDarwinWaitStatus(pid int, raw uint32) ProcWaitResult {
	status := raw & 0x7f
	code := (raw >> 8) & 0xff
	switch {
	case status == darwinStatusExited:
		return ProcWaitResult{PID: pid, Exited: true, ExitCode: int(code)}
	case status == darwinStatusStopped && code == darwinStopCodeResumed:
		return ProcWaitResult{PID: pid, Continued: true}
	case status == darwinStatusStopped:
		return ProcWaitResult{PID: pid, Stopped: true, StopSig: unix.Signal(code)}
	}
	return ProcWaitResult{PID: pid, Signaled: true, Signal: unix.Signal(status)}
}

func decodeWaitStatus(pid int, ws unix.WaitStatus) ProcWaitResult {
	if runtime.GOOS == "darwin" {
		return decodeDarwinWaitStatus(pid, uint32(ws))
	}
	res := ProcWaitResult{PID: pid}
	switch {
	case ws.Exited():
		res.Exited = true
		res.ExitCode = ws.ExitStatus()
	case ws.Signaled():
		res.Signaled = true
		res.Signal = ws.Signal()
	case ws.Stopped():
		res.Stopped = true
		res.StopSig = ws.StopSignal()
	case ws.Continued():
		res.Continued = true
	}
	return res
}

func SendSignal(pgid int, sig unix.Signal) error {
	if pgid <= 0 {
		return errors.New("sys: invalid process group id")
	}
	err := unix.Kill(-pgid, sig)
	if sig == unix.SIGTERM || sig == unix.SIGHUP {
		_ = unix.Kill(-pgid, unix.SIGCONT)
	}
	return err
}

var giveTTYMu sync.Mutex

func restoreDefaultAfterIgnore(sig os.Signal) {
	replacesIgnore := make(chan os.Signal, 1)
	signal.Notify(replacesIgnore, sig)
	signal.Reset(sig)
}

func GiveTerminal(ttyFD int, pgid int) error {
	if ttyFD < 0 || pgid <= 0 {
		return errors.New("sys: invalid tty fd or pgid")
	}
	giveTTYMu.Lock()
	defer giveTTYMu.Unlock()
	signal.Ignore(unix.SIGTTOU)
	defer restoreDefaultAfterIgnore(unix.SIGTTOU)
	for {
		err := unix.IoctlSetPointerInt(ttyFD, unix.TIOCSPGRP, pgid)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func findControllingTTYFD(stdin io.Reader, stdout, stderr io.Writer) (int, int, bool) {
	candidates := make([]int, 0, 4)
	if f, ok := stdin.(*os.File); ok && f != nil {
		candidates = append(candidates, int(f.Fd()))
	}
	if f, ok := stdout.(*os.File); ok && f != nil {
		candidates = append(candidates, int(f.Fd()))
	}
	if f, ok := stderr.(*os.File); ok && f != nil {
		candidates = append(candidates, int(f.Fd()))
	}
	candidates = append(candidates, int(os.Stdin.Fd()))
	for _, fd := range candidates {
		if curPGID, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP); err == nil {
			return fd, curPGID, true
		}
	}
	return -1, 0, false
}
