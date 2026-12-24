//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileAccessChecks_PermissionOfOtherUsers_DoesNotCount(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read and write every file")
	}
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"others": 0o077, "owner": 0o700} {
		path := writeFixture(t, dir, name, "x")
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		file string
		want int
	}{{"others", 1}, {"owner", 0}, {"missing", 1}} {
		for _, op := range []string{"-r", "-w", "-x"} {
			for _, line := range []string{
				"[ " + op + " " + tc.file + " ]",
				"test " + op + " " + tc.file,
				"[[ " + op + " " + tc.file + " ]]",
			} {
				if run := runLine(dir, line); run.code != tc.want || run.stderr != "" {
					t.Errorf("%s: code=%d stderr=%q, want code %d", line, run.code, run.stderr, tc.want)
				}
			}
		}
	}
}
