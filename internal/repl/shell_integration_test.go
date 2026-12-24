package repl

import (
	"os"
	"strings"
	"testing"
)

func typeWithShellIntegration(t *testing.T, enabled bool) string {
	t.Helper()
	ty := newTypist(t, 80, 10, Config{
		OSCIntegration: enabled,
		CurrentDirFunc: func() string { return "/tmp/my project" },
	})
	ty.press("echo hi\r", nil)
	ty.expectLine("echo hi")
	ty.editor.EmitCommandStart()
	ty.editor.EmitCommandEnd(42)
	output, err := os.ReadFile(ty.output.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func TestShellIntegration_Enabled_EmitsMarksInOrder(t *testing.T) {
	output := typeWithShellIntegration(t, true)
	rest := output
	for _, mark := range []string{
		"\x1b]7;file://", "/tmp/my%20project\x07",
		"\x1b]133;A\x07", "\x1b]133;B\x07", "\x1b]133;C\x07", "\x1b]133;D;42\x07",
	} {
		at := strings.Index(rest, mark)
		if at < 0 {
			t.Fatalf("mark %q is missing or out of order in %q", mark, output)
		}
		rest = rest[at+len(mark):]
	}
	if n := strings.Count(output, "\x1b]133;A\x07"); n != 1 {
		t.Fatalf("prompt start was marked %d times", n)
	}
}

func TestShellIntegration_Disabled_EmitsNoMarks(t *testing.T) {
	if output := typeWithShellIntegration(t, false); strings.Contains(output, "\x1b]") {
		t.Fatalf("output has marks: %q", output)
	}
}

func TestDropControlCharacters_HostName_IsSafe(t *testing.T) {
	if got := dropControlCharacters("my\x1b]7;bad\x07host\nname\x7f"); got != "my]7;badhostname" {
		t.Fatalf("host = %q", got)
	}
}
