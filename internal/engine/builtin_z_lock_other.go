//go:build !unix

package engine

func withZFileLock(_ string, fn func() error) error {
	return fn()
}
