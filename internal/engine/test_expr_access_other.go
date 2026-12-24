//go:build !unix

package engine

import "os"

func isReadable(path string) bool {
	return hasPermission(path, 0o444)
}

func isWritable(path string) bool {
	return hasPermission(path, 0o222)
}

func isExecutable(path string) bool {
	return hasPermission(path, 0o111)
}

func hasPermission(path string, bits os.FileMode) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().Perm()&bits != 0
}
