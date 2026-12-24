//go:build linux || darwin

package sys

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestUsageFromBlocks_ReservedBlocks_AreExcludedFromPercent(t *testing.T) {
	got := usageFromBlocks(1000, 400, 100, 512)
	want := DFEntry{TotalBytes: 512000, UsedBytes: 307200, AvailBytes: 51200}
	if got.TotalBytes != want.TotalBytes || got.UsedBytes != want.UsedBytes || got.AvailBytes != want.AvailBytes {
		t.Fatalf("usage = %+v", got)
	}
	if got.UsePct < 85.7 || got.UsePct > 85.72 {
		t.Fatalf("use = %f, want 600/700", got.UsePct)
	}
	if empty := usageFromBlocks(0, 0, 0, 4096); empty.UsePct != 0 || empty.UsedBytes != 0 {
		t.Fatalf("empty file system = %+v", empty)
	}
}

func TestDiskFreePath_MissingPath_ReturnsError(t *testing.T) {
	if _, err := DiskFreePath(filepath.Join(t.TempDir(), "absent")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
}
