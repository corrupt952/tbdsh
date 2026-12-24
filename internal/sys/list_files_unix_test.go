//go:build unix

package sys

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestListFiles_SpecialFiles_HaveTheirKind(t *testing.T) {
	root, err := os.MkdirTemp("", "kind")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := unix.Mkfifo(filepath.Join(root, "p"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"p": "fifo"}
	if ln, err := net.Listen("unix", filepath.Join(root, "s")); err == nil {
		t.Cleanup(func() { _ = ln.Close() })
		want["s"] = "socket"
	}
	entries, err := ListFiles(context.Background(), root, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Kind != want[e.Name] {
			t.Errorf("%s: kind = %q, want %q", e.Name, e.Kind, want[e.Name])
		}
	}
	null, err := ListFiles(context.Background(), os.DevNull, false, false)
	if err != nil || len(null) != 1 || null[0].Kind != "char" {
		t.Errorf("null device = %+v, %v", null, err)
	}
}
