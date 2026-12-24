//go:build linux || darwin || freebsd || openbsd || netbsd

package repl

import (
	"os"
	"os/signal"

	"golang.org/x/sys/unix"
)

const supportsInputPoll = true

func notifyResize(resized chan<- os.Signal) {
	signal.Notify(resized, unix.SIGWINCH)
}

func waitInputReadable(fd int, timeoutMs int) bool {
	if fd < 0 {
		return false
	}
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(fds, timeoutMs)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			return false
		}
		return fds[0].Revents&(unix.POLLIN|unix.POLLERR|unix.POLLHUP) != 0
	}
}
