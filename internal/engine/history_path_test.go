package engine

import (
	"testing"

	"github.com/corrupt952/tbdsh/internal/repl"
)

func TestHistoryPath_EnvironmentOverride_PrefersTheShellSpecificName(t *testing.T) {
	t.Setenv("TBDSH_HISTFILE", "/tmp/custom_tbdsh_hist")
	if got := repl.DefaultHistoryPath(); got != "/tmp/custom_tbdsh_hist" {
		t.Fatalf("path = %q", got)
	}
	t.Setenv("TBDSH_HISTFILE", "")
	t.Setenv("HISTFILE", "/tmp/custom_histfile")
	if got := repl.DefaultHistoryPath(); got != "/tmp/custom_histfile" {
		t.Fatalf("path = %q", got)
	}
}
