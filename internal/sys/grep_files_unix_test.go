//go:build unix

package sys

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func grepWithin(t *testing.T, path string, recursive bool) []GrepMatch {
	t.Helper()
	result := make(chan []GrepMatch, 1)
	go func() {
		matches, err := GrepFiles(context.Background(), "needle", []string{path}, recursive, false, 0)
		if err != nil {
			t.Error(err)
		}
		result <- matches
	}()
	select {
	case matches := <-result:
		return matches
	case <-time.After(10 * time.Second):
		if fd, err := unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK, 0); err == nil {
			_ = unix.Close(fd)
		}
		t.Fatal("GrepFiles did not return")
		return nil
	}
}

func TestGrepFiles_FifoInsideDirectory_IsSkipped(t *testing.T) {
	root := t.TempDir()
	writeText(t, filepath.Join(root, "f"), "needle\n")
	if err := unix.Mkfifo(filepath.Join(root, "p"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, recursive := range []bool{false, true} {
		if got, want := found(grepWithin(t, root, recursive), root), "f:1"; got != want {
			t.Fatalf("recursive=%v: found = %q, want %q", recursive, got, want)
		}
	}
}

func TestGrepFiles_NamedFifo_IsRead(t *testing.T) {
	root := t.TempDir()
	fifo := filepath.Join(root, "p")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	written := make(chan error, 1)
	go func() {
		fd, err := unix.Open(fifo, unix.O_WRONLY, 0)
		if err == nil {
			_, err = unix.Write(fd, []byte("needle\nother\nneedle\n"))
			_ = unix.Close(fd)
		}
		written <- err
	}()
	if got, want := found(grepWithin(t, fifo, false), root), "p:1 p:3"; got != want {
		t.Errorf("found = %q, want %q", got, want)
	}
	if err := <-written; err != nil {
		t.Error(err)
	}
}
