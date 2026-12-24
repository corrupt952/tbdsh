package sys

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeSized(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func chmodForTest(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission bits are not enforced")
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
}

func rootUsage(t *testing.T, root string, opts DUOptions) DUEntry {
	t.Helper()
	entries, err := DiskUsage(context.Background(), root, opts)
	if err != nil {
		t.Fatalf("DiskUsage: %v", err)
	}
	for _, e := range entries {
		if e.Depth == 0 {
			return e
		}
	}
	t.Fatalf("no root entry in %+v", entries)
	return DUEntry{}
}

func TestDiskUsage_UnreadableRoot_ReturnsPermissionError(t *testing.T) {
	for name, mode := range map[string]os.FileMode{"no access": 0, "no search": 0o600, "no read": 0o300} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "locked")
			writeSized(t, filepath.Join(root, "f"), 10)
			chmodForTest(t, root, mode)
			entries, err := DiskUsage(context.Background(), root, DUOptions{})
			if !errors.Is(err, fs.ErrPermission) {
				t.Fatalf("entries = %+v, err = %v, want a permission error", entries, err)
			}
		})
	}
}

func TestDiskUsage_UnreadableSubdirectory_CountsTheRest(t *testing.T) {
	root := t.TempDir()
	writeSized(t, filepath.Join(root, "open", "f"), 10)
	writeSized(t, filepath.Join(root, "locked", "g"), 1000)
	chmodForTest(t, filepath.Join(root, "locked"), 0)
	got := rootUsage(t, root, DUOptions{})
	if got.Files != 1 || got.ApparentBytes != 10 || got.Dirs != 2 {
		t.Fatalf("root = %+v, want 1 file of 10 bytes in 2 dirs", got)
	}
}

func TestDiskUsage_Exclude_MatchesNamesAndRelativePaths(t *testing.T) {
	root := t.TempDir()
	writeSized(t, filepath.Join(root, "keep"), 1)
	writeSized(t, filepath.Join(root, "a.log"), 2)
	writeSized(t, filepath.Join(root, "sub", "vendor", "b"), 4)
	writeSized(t, filepath.Join(root, "sub", "c.log"), 8)
	writeSized(t, filepath.Join(root, "vendor"), 16)
	cases := []struct {
		exclude []string
		bytes   int64
	}{
		{nil, 31},
		{[]string{"*.log"}, 21},
		{[]string{"vendor"}, 11},
		{[]string{"sub/vendor"}, 27},
		{[]string{"./sub/*.log"}, 23},
		{[]string{"", "a.log", "c.log"}, 21},
	}
	for _, tc := range cases {
		if got := rootUsage(t, root, DUOptions{Exclude: tc.exclude}); got.ApparentBytes != tc.bytes {
			t.Errorf("exclude %q: apparent = %d, want %d", tc.exclude, got.ApparentBytes, tc.bytes)
		}
	}
}

func TestDiskUsage_MalformedExcludePattern_ReturnsError(t *testing.T) {
	root := t.TempDir()
	writeSized(t, filepath.Join(root, "keep"), 1)
	for _, pattern := range []string{"[", "a[b", "sub/[a-"} {
		entries, err := DiskUsage(context.Background(), root, DUOptions{Exclude: []string{pattern}})
		if !errors.Is(err, filepath.ErrBadPattern) {
			t.Errorf("exclude %q: entries = %+v, err = %v, want ErrBadPattern", pattern, entries, err)
		}
	}
}

func TestDiskUsage_FileAndMissingRoot_ReportSizeAndError(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "f")
	writeSized(t, file, 123)
	entries, err := DiskUsage(context.Background(), file, DUOptions{})
	if err != nil || len(entries) != 1 || entries[0].ApparentBytes != 123 || entries[0].Files != 1 || entries[0].Path != file {
		t.Fatalf("entries = %+v, err = %v", entries, err)
	}
	if _, err := DiskUsage(context.Background(), filepath.Join(root, "absent"), DUOptions{}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
	empty := t.TempDir()
	if got := rootUsage(t, empty, DUOptions{}); got.Files != 0 || got.Dirs != 0 || got.ApparentBytes != 0 {
		t.Fatalf("empty root = %+v", got)
	}
}
