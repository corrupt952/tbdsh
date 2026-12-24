package engine

import (
	"strings"
	"testing"
)

func TestExit_WithoutArgument_UsesLastExitCode(t *testing.T) {
	for _, tc := range []struct {
		line string
		want int
	}{
		{`false; exit`, 1},
		{`true; exit`, 0},
		{`[ -Q x ]; exit`, 2},
		{`false || exit`, 1},
		{`false; exit 0`, 0},
		{`true; exit 3`, 3},
	} {
		if run := runLine(t.TempDir(), tc.line); run.code != tc.want {
			t.Errorf("%s: code=%d, want %d", tc.line, run.code, tc.want)
		}
	}
}

func TestReturn_WithoutArgument_UsesLastExitCode(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{`fn f() { false; return }; f; echo $?`, "1"},
		{`fn f() { true; return }; false; f; echo $?`, "0"},
		{`fn f() { false; return 4 }; f; echo $?`, "4"},
	} {
		if run := runLine(t.TempDir(), tc.line); strings.TrimSpace(run.stdout) != tc.want {
			t.Errorf("%s: printed %q, want %s", tc.line, run.stdout, tc.want)
		}
	}
}
