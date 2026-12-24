package sys

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func found(matches []GrepMatch, root string) string {
	var out []string
	for _, m := range matches {
		rel, _ := filepath.Rel(root, m.Path)
		out = append(out, filepath.ToSlash(rel)+":"+strconv.FormatInt(m.LineNo, 10))
	}
	return strings.Join(out, " ")
}

func grep(t *testing.T, pattern string, paths []string, recursive bool, limit int) []GrepMatch {
	t.Helper()
	matches, err := GrepFiles(context.Background(), pattern, paths, recursive, false, limit)
	if err != nil {
		t.Fatalf("GrepFiles: %v", err)
	}
	return matches
}

func writeText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGrepFiles_LineLongerThanMegabyte_SearchesWholeFile(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "long")
	writeText(t, file, "needle 1\n"+strings.Repeat("x", 3<<20)+"needle 2\nneedle 3\r\nneedle 4")
	matches := grep(t, "needle", []string{file}, false, 0)
	if got, want := found(matches, root), "long:1 long:2 long:3 long:4"; got != want {
		t.Fatalf("found = %q, want %q", got, want)
	}
	if len(matches[1].Line) != 3<<20+len("needle 2") || matches[2].Line != "needle 3" {
		t.Fatalf("line lengths = %d, %q", len(matches[1].Line), matches[2].Line)
	}
}

func TestGrepFiles_UnreadableNamedFile_ReturnsPermissionError(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "secret")
	writeText(t, file, "needle\n")
	chmodForTest(t, file, 0)
	matches, err := GrepFiles(context.Background(), "needle", []string{file}, false, false, 0)
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("matches = %+v, err = %v, want a permission error", matches, err)
	}
}

func TestGrepFiles_UnreadableRootDirectory_ReturnsPermissionError(t *testing.T) {
	for _, recursive := range []bool{false, true} {
		root := filepath.Join(t.TempDir(), "locked")
		writeText(t, filepath.Join(root, "f"), "needle\n")
		chmodForTest(t, root, 0)
		matches, err := GrepFiles(context.Background(), "needle", []string{root}, recursive, false, 0)
		if !errors.Is(err, fs.ErrPermission) {
			t.Errorf("recursive=%v: matches = %+v, err = %v, want a permission error", recursive, matches, err)
		}
	}
}

func TestGrepFiles_UnreadableFileInTree_SearchesTheRest(t *testing.T) {
	root := t.TempDir()
	writeText(t, filepath.Join(root, "open"), "needle\n")
	writeText(t, filepath.Join(root, "secret"), "needle\n")
	writeText(t, filepath.Join(root, "locked", "f"), "needle\n")
	chmodForTest(t, filepath.Join(root, "secret"), 0)
	chmodForTest(t, filepath.Join(root, "locked"), 0)
	if got, want := found(grep(t, "needle", []string{root}, true, 0), root), "open:1"; got != want {
		t.Fatalf("found = %q, want %q", got, want)
	}
}

func TestGrepFiles_SymlinkToDirectoryAsOperand_IsSearched(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	root := t.TempDir()
	writeText(t, filepath.Join(root, "real", "sub", "f"), "needle\n")
	link := filepath.Join(root, "link")
	if err := os.Symlink("real", link); err != nil {
		t.Fatal(err)
	}
	if got, want := found(grep(t, "needle", []string{link}, true, 0), root), "link/sub/f:1"; got != want {
		t.Fatalf("recursive found = %q, want %q", got, want)
	}
}

func TestGrepFiles_MatchLimit_KeepsFirstMatchesInPathOrder(t *testing.T) {
	root := t.TempDir()
	writeText(t, filepath.Join(root, "a"), strings.Repeat("filler line\n", 200000)+"needle\n")
	for i := 0; i < 40; i++ {
		writeText(t, filepath.Join(root, "b"+strconv.Itoa(10+i)), "needle\nneedle\n")
	}
	if got, want := found(grep(t, "needle", []string{root}, false, 3), root), "a:200001 b10:1 b10:2"; got != want {
		t.Fatalf("found = %q, want %q", got, want)
	}
}

func TestGrepFiles_BadPatternMissingPathAndEmpty_Behave(t *testing.T) {
	root := t.TempDir()
	if _, err := GrepFiles(context.Background(), "(", []string{root}, false, false, 0); err == nil {
		t.Error("bad pattern was accepted")
	}
	if _, err := GrepFiles(context.Background(), "x", []string{filepath.Join(root, "absent")}, false, false, 0); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing path: err = %v", err)
	}
	if got := grep(t, "x", []string{root}, true, 0); len(got) != 0 {
		t.Errorf("empty dir: %+v", got)
	}
	writeText(t, filepath.Join(root, "empty"), "")
	if got := grep(t, "", []string{filepath.Join(root, "empty")}, false, 0); len(got) != 0 {
		t.Errorf("empty file: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := GrepFiles(ctx, "x", []string{root}, false, false, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: err = %v", err)
	}
}
