package engine

import "testing"

func TestCompletion_AfterListOperator_OffersCommands(t *testing.T) {
	s := NewSession(Options{})
	s.cwd = t.TempDir()
	for _, line := range []string{"ls || c", "ls && c", "ls ; c", "ls ||c"} {
		offered := make(map[string]bool)
		for _, cand := range s.Complete(line, len(line)) {
			offered[cand.Value] = true
		}
		if !offered["cd"] || !offered["command"] {
			t.Errorf("%q: cd and command are not offered", line)
		}
	}
}

func TestCompletion_AfterPipe_OffersOnlyInputConsumers(t *testing.T) {
	s := NewSession(Options{})
	s.cwd = t.TempDir()
	for _, line := range []string{"ls | ", "ls |"} {
		offered := make(map[string]bool)
		for _, cand := range s.Complete(line, len(line)) {
			offered[cand.Value] = true
		}
		if !offered["where"] || offered["cd"] {
			t.Errorf("%q: where=%v cd=%v, want only commands that read input", line, offered["where"], offered["cd"])
		}
	}
}
