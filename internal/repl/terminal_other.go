//go:build !(linux || darwin || freebsd || openbsd || netbsd)

package repl

import "os"

const supportsInputPoll = false

func notifyResize(chan<- os.Signal) {}

func waitInputReadable(int, int) bool {
	return false
}
