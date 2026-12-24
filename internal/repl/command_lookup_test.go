package repl

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHighlight_DefaultCommandLookup_ColorsExistingCommandsGreen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("relies on executable bits")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	if err := os.WriteFile(filepath.Join(home, "tool"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"tool": true, "~/tool": true, "absent": false, "~/": false, home + "/tool": true} {
		if got := commandExists(name); got != want {
			t.Errorf("commandExists(%q) = %v, want %v", name, got, want)
		}
	}
}
