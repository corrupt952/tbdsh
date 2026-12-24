//go:build darwin

package sys

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestDarwinScan_DirentFallback_MatchesBulkListing(t *testing.T) {
	root := t.TempDir()
	writeSized(t, filepath.Join(root, "f"), 100)
	writeSized(t, filepath.Join(root, "skip.log"), 1000)
	writeSized(t, filepath.Join(root, "sub", "g"), 10)
	if err := os.Link(filepath.Join(root, "f"), filepath.Join(root, "hard")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("f", filepath.Join(root, "soft")); err != nil {
		t.Fatal(err)
	}
	scan := func(list func(*darwinScan)) (duTotals, int) {
		fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer unix.Close(fd)
		run := &duRun{absRoot: root, opts: DUOptions{Exclude: []string{"*.log"}}}
		s := &darwinScan{ctx: context.Background(), run: run, seen: &inodeSet{}, dirFD: fd, task: duTask{node: &duNode{path: root}}}
		list(s)
		if run.firstErr != nil {
			t.Fatal(run.firstErr)
		}
		return s.totals, len(s.children)
	}
	bulk, bulkDirs := scan(func(s *darwinScan) { s.readBulk(make([]byte, darwinBulkBufSize)) })
	fallback, fallbackDirs := scan((*darwinScan).readDirents)
	if bulk != fallback || bulkDirs != fallbackDirs || fallback.files != 2 || fallback.apparentBytes != 101 || fallbackDirs != 1 {
		t.Fatalf("bulk = %+v %d, fallback = %+v %d", bulk, bulkDirs, fallback, fallbackDirs)
	}
}
