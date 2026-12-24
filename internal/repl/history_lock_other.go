//go:build !(linux || darwin || freebsd || openbsd || netbsd)

package repl

import "sync"

var historyFileMutex sync.Mutex

func lockHistoryFile(string) (unlock func(), err error) {
	historyFileMutex.Lock()
	return historyFileMutex.Unlock, nil
}
