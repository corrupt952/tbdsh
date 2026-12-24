package engine

import (
	"strings"
	"testing"
)

func TestWhich_Builtin_SaysSo(t *testing.T) {
	s, stdout, stderr := newCSVSession(t)
	if code := s.builtinWhich([]string{"ls"}, stdout, stderr); code != 0 || !strings.Contains(stdout.String(), "builtin") {
		t.Fatalf("code=%d stdout=%q", code, stdout.String())
	}
}

func TestHelp_NoArguments_ListsBuiltins(t *testing.T) {
	s, stdout, _ := newCSVSession(t)
	if code := s.builtinHelp(nil, stdout); code != 0 {
		t.Fatalf("code=%d", code)
	}
	for _, want := range []string{"env-apply", "env-rollback", "last"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help misses %q", want)
		}
	}
}
