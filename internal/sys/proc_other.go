//go:build !unix

package sys

import "errors"

var errProcUnsupported = errors.New("sys: process job control is not supported on this platform")

type ProcHandle struct {
	PID  int
	PGID int
}

func StartProc(spec ProcSpec) (*ProcHandle, error) {
	return nil, errProcUnsupported
}

func (h *ProcHandle) RestoreTerminal() error {
	return nil
}

func WaitProcStatus(pid int, flags int) (ProcWaitResult, error) {
	return ProcWaitResult{}, errProcUnsupported
}

func GiveTerminal(ttyFD int, pgid int) error {
	return errProcUnsupported
}
