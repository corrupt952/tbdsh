package engine

import (
	"os"
	"testing"
)

func TestDynamicCompletion_CommandNotKnownToAnswerQueries_IsNotRun(t *testing.T) {
	tool := newHelpTool(t, "deploytool", "echo deployed\n")
	for _, line := range []string{"deploytool ", "deploytool pro", "deploytool run pro"} {
		tool.session.Complete(line, len(line))
	}
	if _, err := os.Stat(tool.calls); !os.IsNotExist(err) {
		t.Errorf("completion ran a command that is not known to answer queries: %v", err)
	}
}
