//go:build unix

package engine

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func withZFileLock(zPath string, fn func() error) error {
	dir := filepath.Dir(zPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fn()
	}
	f, err := os.OpenFile(zPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fn()
	}
	defer f.Close()
	for {
		if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return fn()
		}
		break
	}
	return fn()
}
