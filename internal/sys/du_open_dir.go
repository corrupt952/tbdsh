//go:build linux || darwin

package sys

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const openDirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC

func openDirectory(path string) (int, error) {
	fd, err := unix.Open(path, openDirFlags|unix.O_NOFOLLOW, 0)
	if !errors.Is(err, unix.ENAMETOOLONG) {
		return fd, err
	}
	return openDirectoryByComponent(path)
}

func openDirectoryByComponent(path string) (int, error) {
	fd, err := unix.Open(string(filepath.Separator), openDirFlags, 0)
	if err != nil {
		return -1, err
	}
	names := strings.FieldsFunc(path, func(r rune) bool { return r == filepath.Separator })
	for i, name := range names {
		flags := openDirFlags
		if i == len(names)-1 {
			flags |= unix.O_NOFOLLOW
		}
		next, err := unix.Openat(fd, name, flags, 0)
		_ = unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
	}
	return fd, nil
}
