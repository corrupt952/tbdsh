//go:build unix

package sys

import (
	"context"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func buildDeepTree(t *testing.T, root string, levels int) {
	t.Helper()
	name := strings.Repeat("d", 200)
	dir, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fds := []int{dir}
	t.Cleanup(func() {
		for i := len(fds) - 1; i > 0; i-- {
			_ = unix.Unlinkat(fds[i], "f", 0)
			_ = unix.Close(fds[i])
			_ = unix.Unlinkat(fds[i-1], name, unix.AT_REMOVEDIR)
		}
		_ = unix.Close(fds[0])
	})
	for i := 0; i < levels; i++ {
		if err := unix.Mkdirat(dir, name, 0o755); err != nil {
			t.Fatal(err)
		}
		dir, err = unix.Openat(dir, name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
		if err != nil {
			t.Fatal(err)
		}
		fds = append(fds, dir)
		file, err := unix.Openat(dir, "f", unix.O_CREAT|unix.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := unix.Write(file, []byte("x")); err != nil {
			t.Fatal(err)
		}
		_ = unix.Close(file)
	}
}

func TestDiskUsage_PathsLongerThanPathMax_CountsEveryFile(t *testing.T) {
	const levels = 30
	root, err := os.MkdirTemp("", "deep")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(root) })
	buildDeepTree(t, root, levels)
	for _, opts := range []DUOptions{{Summarize: true}, {}, {MaxDepth: 25}} {
		entries, err := DiskUsage(context.Background(), root, opts)
		if err != nil {
			t.Fatalf("%+v: %v", opts, err)
		}
		for _, e := range entries {
			if e.Depth == 0 && (e.Files != levels || e.Dirs != levels || e.ApparentBytes != levels) {
				t.Errorf("%+v: root = %d files, %d dirs, %d bytes, want %d each", opts, e.Files, e.Dirs, e.ApparentBytes, levels)
			}
		}
	}
}
