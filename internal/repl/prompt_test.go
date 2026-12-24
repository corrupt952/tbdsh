package repl

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultPrompt_RepositoryAndFailure_ShowsBranchAndExitCode(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".git", "HEAD"), "abcdef1234567890\n")
	if got := StripANSI(DefaultPrompt(root, 42)); !strings.HasSuffix(got, " (abcdef1) ✗42 ❯ ") {
		t.Fatalf("prompt = %q", got)
	}
}

func TestDefaultPrompt_InsideHome_IsAbbreviated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for dir, want := range map[string]string{
		home:                             "~ ❯ ",
		filepath.Join(home, "src"):       filepath.Join("~", "src") + " ❯ ",
		home + "-other":                  home + "-other ❯ ",
		filepath.Join(home, "src") + "/": filepath.Join("~", "src") + " ❯ ",
	} {
		if got := StripANSI(DefaultPrompt(dir, 0)); got != want {
			t.Errorf("prompt for %q = %q, want %q", dir, got, want)
		}
	}
}

func TestFormatRightPrompt_DurationAndTableShape(t *testing.T) {
	cases := []struct {
		elapsed    time.Duration
		rows, cols int
		want       string
	}{
		{10 * time.Millisecond, 0, 0, ""},
		{142 * time.Millisecond, 142, 6, "142ms 142×6"},
		{2500 * time.Millisecond, 0, 0, "2.5s"},
		{90 * time.Second, 0, 0, "1m30s"},
		{0, 3, 2, "3×2"},
	}
	for _, tc := range cases {
		if got := StripANSI(FormatRightPrompt(tc.elapsed, tc.rows, tc.cols)); got != tc.want {
			t.Errorf("FormatRightPrompt(%v, %d, %d) = %q, want %q", tc.elapsed, tc.rows, tc.cols, got, tc.want)
		}
	}
}
