//go:build unix

package engine

import "golang.org/x/sys/unix"

func isReadable(path string) bool {
	return unix.Access(path, unix.R_OK) == nil
}

func isWritable(path string) bool {
	return unix.Access(path, unix.W_OK) == nil
}

func isExecutable(path string) bool {
	return unix.Access(path, unix.X_OK) == nil
}
