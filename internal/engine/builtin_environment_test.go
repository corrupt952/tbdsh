package engine

import (
	"os/exec"
	"strings"
	"testing"
)

func TestEnv_WithArguments_RunsExternalEnv(t *testing.T) {
	if _, err := exec.LookPath("env"); err != nil {
		t.Skip("external env not installed")
	}
	dir := t.TempDir()
	for _, tc := range []struct{ line, want string }{
		{`env TBDSH_PROBE=1 sh -c 'echo "probe=$TBDSH_PROBE"'`, "probe=1"},
		{`export TBDSH_PROBE=2; env -u TBDSH_PROBE sh -c 'echo "probe=$TBDSH_PROBE"'`, "probe="},
		{`env sh -c 'exit 3'; echo $?`, "3"},
	} {
		if run := runLine(dir, tc.line); strings.TrimSpace(run.stdout) != tc.want {
			t.Errorf("%s: code=%d, %d bytes of output, want %q", tc.line, run.code, len(run.stdout), tc.want)
		}
	}
}

func TestEnvApply_NuRecordsOfDifferentWidths_AreAllApplied(t *testing.T) {
	run := runLine(t.TempDir(), `export OLD=1; env-apply -q --format nu "set,NEW,value\nhide,OLD"; echo "[$NEW][$OLD]"`)
	if strings.TrimSpace(run.stdout) != "[value][]" {
		t.Errorf("stdout=%q message=%q, want NEW set and OLD removed", run.stdout, run.message())
	}
}

func TestEnv_WithArgumentsInReadOnlyScope_Fails(t *testing.T) {
	run := runLine(t.TempDir(), `sandbox --ro { env A=1 echo ran }`)
	if run.code == 0 || strings.Contains(run.stdout, "ran") || !strings.Contains(run.message(), "blocked in read-only") {
		t.Errorf("env with arguments in a read-only scope: code=%d message=%q, want a denial", run.code, run.message())
	}
	run = runLine(t.TempDir(), `sandbox --ro { env }`)
	if run.code != 0 || !strings.Contains(run.stdout, "PWD=") {
		t.Errorf("env without arguments in a read-only scope: code=%d, %d bytes of output", run.code, len(run.stdout))
	}
}
