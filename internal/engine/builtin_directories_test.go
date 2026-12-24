package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectoryStack_PushListPop_ReturnsToThePreviousDirectory(t *testing.T) {
	ctx := context.Background()
	s, stdout, stderr := newCSVSession(t)
	tmp := t.TempDir()
	dirA := filepath.Join(tmp, "dirA")
	dirB := filepath.Join(tmp, "dirB")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.builtinCd(ctx, []string{dirA}, stdout, stderr)
	if code := s.builtinPushd(ctx, []string{dirB}, stdout, stderr); code != 0 {
		t.Fatalf("pushd: %s", stderr.String())
	}
	stdout.Reset()
	if code := s.builtinDirs(stdout); code != 0 {
		t.Fatalf("dirs: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), dirB) || !strings.Contains(stdout.String(), dirA) {
		t.Fatalf("dirs = %q", stdout.String())
	}
	if code := s.builtinPopd(ctx, stdout, stderr); code != 0 || s.Cwd() != dirA {
		t.Fatalf("popd: code=%d cwd=%q stderr=%q", code, s.Cwd(), stderr.String())
	}
}
