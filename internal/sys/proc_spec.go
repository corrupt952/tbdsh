package sys

import (
	"io"
	"syscall"
)

type ProcSpec struct {
	Path          string
	Args          []string
	Dir           string
	Env           []string
	Stdin         io.Reader
	Stdout        io.Writer
	Stderr        io.Writer
	ForegroundTTY bool
	Pgid          int
}

type ProcWaitResult struct {
	PID       int
	Exited    bool
	ExitCode  int
	Signaled  bool
	Signal    syscall.Signal
	Stopped   bool
	StopSig   syscall.Signal
	Continued bool
}
