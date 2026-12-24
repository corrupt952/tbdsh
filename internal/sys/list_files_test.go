package sys

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func listed(entries []FileEntry, root string) string {
	var out []string
	for _, e := range entries {
		rel, _ := filepath.Rel(root, e.Path)
		out = append(out, filepath.ToSlash(rel)+":"+e.Kind)
	}
	return strings.Join(out, " ")
}

func TestListFiles_UnreadableRoot_ReturnsPermissionError(t *testing.T) {
	for _, recursive := range []bool{false, true} {
		for name, mode := range map[string]os.FileMode{"no access": 0, "no search": 0o600} {
			t.Run(name, func(t *testing.T) {
				root := filepath.Join(t.TempDir(), "locked")
				writeSized(t, filepath.Join(root, "f"), 1)
				chmodForTest(t, root, mode)
				entries, err := ListFiles(context.Background(), root, recursive, true)
				if !errors.Is(err, fs.ErrPermission) {
					t.Fatalf("recursive=%v: entries = %+v, err = %v, want a permission error", recursive, entries, err)
				}
			})
		}
	}
}

func TestListFiles_UnreadableSubdirectory_ListsTheRest(t *testing.T) {
	root := t.TempDir()
	writeSized(t, filepath.Join(root, "locked", "f"), 1)
	writeSized(t, filepath.Join(root, "open", "g"), 1)
	chmodForTest(t, filepath.Join(root, "locked"), 0)
	entries, err := ListFiles(context.Background(), root, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := listed(entries, root), "locked:dir open:dir open/g:file"; got != want {
		t.Fatalf("listed = %q, want %q", got, want)
	}
}

func TestListFiles_KindsAndHidden_AreReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	root := t.TempDir()
	writeSized(t, filepath.Join(root, "f"), 3)
	writeSized(t, filepath.Join(root, ".h", "inner"), 1)
	if err := os.Mkdir(filepath.Join(root, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("d", filepath.Join(root, "l")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("absent", filepath.Join(root, "broken")); err != nil {
		t.Fatal(err)
	}
	entries, err := ListFiles(context.Background(), root, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := listed(entries, root), "broken:symlink d:dir f:file l:symlink"; got != want {
		t.Errorf("listed = %q, want %q", got, want)
	}
	entries, err = ListFiles(context.Background(), root, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := listed(entries, root), ".h:dir .h/inner:file broken:symlink d:dir f:file l:symlink"; got != want {
		t.Errorf("listed with hidden = %q, want %q", got, want)
	}
	single, err := ListFiles(context.Background(), filepath.Join(root, "f"), true, false)
	if err != nil || len(single) != 1 || single[0].Name != "f" || single[0].Size != 3 || single[0].Kind != "file" {
		t.Errorf("single = %+v, %v", single, err)
	}
	if _, err := ListFiles(context.Background(), filepath.Join(root, "absent"), false, false); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: err = %v", err)
	}
}

func TestListFiles_CanceledContext_ReturnsCanceled(t *testing.T) {
	root := t.TempDir()
	writeSized(t, filepath.Join(root, "f"), 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, recursive := range []bool{false, true} {
		if _, err := ListFiles(ctx, root, recursive, false); !errors.Is(err, context.Canceled) {
			t.Errorf("recursive=%v: err = %v", recursive, err)
		}
	}
}
