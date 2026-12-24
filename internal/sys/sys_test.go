package sys

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDiskUsageBasicAndDepth(t *testing.T) {
	root := t.TempDir()
	sub1 := filepath.Join(root, "sub1")
	sub2 := filepath.Join(sub1, "sub2")
	if err := os.MkdirAll(sub2, 0o755); err != nil {
		t.Fatal(err)
	}
	writeBytes := func(p string, n int) {
		t.Helper()
		if err := os.WriteFile(p, bytes.Repeat([]byte("a"), n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeBytes(filepath.Join(root, "a.txt"), 100)
	writeBytes(filepath.Join(sub1, "b.txt"), 200)
	writeBytes(filepath.Join(sub2, "c.txt"), 300)

	entries, err := DiskUsage(context.Background(), root, DUOptions{Workers: 4})
	if err != nil {
		t.Fatalf("DiskUsage failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries (root, sub1, sub2), got %d: %+v", len(entries), entries)
	}
	var rootEntry DUEntry
	for _, e := range entries {
		if e.Path == root {
			rootEntry = e
		}
	}
	if rootEntry.ApparentBytes != 600 {
		t.Fatalf("expected root ApparentBytes=600, got %d", rootEntry.ApparentBytes)
	}
	if rootEntry.Files != 3 {
		t.Fatalf("expected root Files=3, got %d", rootEntry.Files)
	}
	if rootEntry.Dirs != 2 {
		t.Fatalf("expected root Dirs=2, got %d", rootEntry.Dirs)
	}

	d1, err := DiskUsage(context.Background(), root, DUOptions{MaxDepth: 1, Workers: 2})
	if err != nil {
		t.Fatalf("DiskUsage MaxDepth=1 failed: %v", err)
	}
	if len(d1) != 2 {
		t.Fatalf("expected 2 entries for MaxDepth=1, got %d: %+v", len(d1), d1)
	}
	for _, e := range d1 {
		if e.Path == sub1 && e.ApparentBytes != 500 {
			t.Fatalf("expected sub1 ApparentBytes=500, got %d", e.ApparentBytes)
		}
		if e.Path == root && e.ApparentBytes != 600 {
			t.Fatalf("expected root ApparentBytes=600, got %d", e.ApparentBytes)
		}
	}
}

func TestDiskUsageHardlinkDedup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping hardlink test on windows")
	}
	root := t.TempDir()
	src := filepath.Join(root, "orig.bin")
	dst := filepath.Join(root, "link.bin")
	data := bytes.Repeat([]byte("H"), 4096)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(src, dst); err != nil {
		t.Fatalf("os.Link failed: %v", err)
	}

	entries, err := DiskUsage(context.Background(), root, DUOptions{Workers: 2})
	if err != nil {
		t.Fatalf("DiskUsage failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Files != 1 {
		t.Fatalf("expected Files=1 after hardlink dedup, got %d", entries[0].Files)
	}
	if entries[0].ApparentBytes != int64(len(data)) {
		t.Fatalf("expected ApparentBytes=%d after hardlink dedup, got %d", len(data), entries[0].ApparentBytes)
	}
}

func TestDiskUsageSymlinkNoFollowAndExclude(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "big.bin"), bytes.Repeat([]byte("X"), 10000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "skip.log"), bytes.Repeat([]byte("L"), 500), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "outside_link")); err != nil {
		t.Fatalf("os.Symlink failed: %v", err)
	}

	entries, err := DiskUsage(context.Background(), root, DUOptions{Exclude: []string{"*.log"}})
	if err != nil {
		t.Fatalf("DiskUsage failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry (symlink not followed), got %d: %+v", len(entries), entries)
	}
	if entries[0].ApparentBytes >= 500 {
		t.Fatalf("symlink or excluded file was counted: ApparentBytes=%d", entries[0].ApparentBytes)
	}
}

func TestDiskUsageSummarizeAndDeepNesting(t *testing.T) {
	root := t.TempDir()
	cur := root
	const depth = 72
	for i := 0; i < depth; i++ {
		cur = filepath.Join(cur, "d")
		if err := os.Mkdir(cur, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cur, "f.txt"), bytes.Repeat([]byte("x"), 10), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	wantBytes := int64(depth * 10)
	wantFiles := int64(depth)
	wantDirs := int64(depth)

	full, err := DiskUsage(context.Background(), root, DUOptions{Workers: 4})
	if err != nil {
		t.Fatalf("unlimited DiskUsage failed: %v", err)
	}
	if len(full) != depth+1 {
		t.Fatalf("expected %d entries, got %d", depth+1, len(full))
	}

	sum, err := DiskUsage(context.Background(), root, DUOptions{Summarize: true, Workers: 4})
	if err != nil {
		t.Fatalf("Summarize DiskUsage failed: %v", err)
	}
	if len(sum) != 1 {
		t.Fatalf("expected 1 summarize entry, got %d", len(sum))
	}
	if sum[0].ApparentBytes != wantBytes || sum[0].Files != wantFiles || sum[0].Dirs != wantDirs {
		t.Fatalf("Summarize mismatch: got bytes=%d files=%d dirs=%d, want %d/%d/%d",
			sum[0].ApparentBytes, sum[0].Files, sum[0].Dirs, wantBytes, wantFiles, wantDirs)
	}

	d2, err := DiskUsage(context.Background(), root, DUOptions{MaxDepth: 2, Workers: 4})
	if err != nil {
		t.Fatalf("MaxDepth=2 DiskUsage failed: %v", err)
	}
	if len(d2) != 3 {
		t.Fatalf("expected 3 entries for MaxDepth=2, got %d", len(d2))
	}
	var rootD2 DUEntry
	for _, e := range d2 {
		if e.Path == root {
			rootD2 = e
		}
	}
	if rootD2.ApparentBytes != wantBytes || rootD2.Files != wantFiles || rootD2.Dirs != wantDirs {
		t.Fatalf("MaxDepth=2 root mismatch: got bytes=%d files=%d dirs=%d, want %d/%d/%d",
			rootD2.ApparentBytes, rootD2.Files, rootD2.Dirs, wantBytes, wantFiles, wantDirs)
	}

	excl, err := DiskUsage(context.Background(), root, DUOptions{Summarize: true, Exclude: []string{"*.txt"}, Workers: 4})
	if err != nil {
		t.Fatalf("Exclude DiskUsage failed: %v", err)
	}
	if excl[0].Files != 0 || excl[0].ApparentBytes != 0 || excl[0].Dirs != wantDirs {
		t.Fatalf("Exclude mismatch: got %+v, want files=0 apparent=0 dirs=%d", excl[0], wantDirs)
	}
}

func TestDiskFree(t *testing.T) {
	root := t.TempDir()
	entry, err := DiskFreePath(root)
	if err != nil {
		t.Fatalf("DiskFreePath failed: %v", err)
	}
	if entry.TotalBytes <= 0 {
		t.Fatalf("expected TotalBytes > 0, got %+v", entry)
	}
	if entry.UsePct < 0 || entry.UsePct > 100 {
		t.Fatalf("expected UsePct in [0,100], got %+v", entry)
	}

	all, err := DiskFreeAll()
	if err != nil {
		t.Fatalf("DiskFreeAll failed: %v", err)
	}
	if len(all) == 0 {
		t.Fatalf("expected at least one mounted filesystem")
	}
}

func TestListFilesAndGrepFiles(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "alpha.txt"), []byte("hello world\nfoo bar\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".hidden"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "beta.txt"), []byte("HELLO again\nnothing here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "bin.dat"), []byte("hello\x00world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	nonRec, err := ListFiles(context.Background(), root, false, false)
	if err != nil {
		t.Fatalf("ListFiles non-recursive failed: %v", err)
	}
	if len(nonRec) != 2 {
		t.Fatalf("expected 2 entries without hidden, got %d: %+v", len(nonRec), nonRec)
	}

	recHidden, err := ListFiles(context.Background(), root, true, true)
	if err != nil {
		t.Fatalf("ListFiles recursive+hidden failed: %v", err)
	}
	if len(recHidden) != 5 {
		t.Fatalf("expected 5 entries with recursive+hidden, got %d: %+v", len(recHidden), recHidden)
	}

	matches, err := GrepFiles(context.Background(), "hello", []string{root}, true, true, 0)
	if err != nil {
		t.Fatalf("GrepFiles failed: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches (skipping binary file), got %d: %+v", len(matches), matches)
	}

	limited, err := GrepFiles(context.Background(), "hello", []string{root}, true, true, 1)
	if err != nil {
		t.Fatalf("GrepFiles maxMatches failed: %v", err)
	}
	if len(limited) != 1 {
		t.Fatalf("expected 1 match with maxMatches=1, got %d", len(limited))
	}
}
