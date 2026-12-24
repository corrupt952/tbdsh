package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func execForOutput(t *testing.T, src string) (stdout, stderr string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var out, errOut bytes.Buffer
	session := NewSession(Options{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut})
	defer session.Close()
	res := session.Exec(ctx, src)
	if ctx.Err() != nil {
		t.Fatalf("%q did not finish", src)
	}
	if res.Err != nil {
		errOut.WriteString(res.Err.Error())
	}
	return out.String(), errOut.String(), res.ExitCode
}

func TestExpandParameter_BracketPattern_MatchesZsh(t *testing.T) {
	for src, want := range map[string]string{
		`x=abc123; echo ${x%%[0-9]*}`:   "abc\n",
		`x=abc123; echo ${x#[a-c]}`:     "bc123\n",
		`x=abc123; echo ${x//[!0-9]/}`:  "123\n",
		`x=abc123; echo ${x//[^a-z]/_}`: "abc___\n",
		`x=a]b; echo ${x//[]]/-}`:       "a-b\n",
		`x=a[b; echo ${x#a[}`:           "b\n",
	} {
		stdout, stderr, code := execForOutput(t, src)
		if stdout != want || code != 0 {
			t.Errorf("%s: stdout = %q, stderr = %q, code = %d, want %q", src, stdout, stderr, code, want)
		}
	}
}

func TestUnset_ExportedVariable_LeavesChildEnvironment(t *testing.T) {
	stdout, stderr, code := execForOutput(t, `export A=1; unset A; sh -c 'echo ${A-none}'`)
	if stdout != "none\n" || code != 0 {
		t.Fatalf("stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
}

func TestIf_ConditionFailsToEvaluate_ReportsAndRunsNextStatement(t *testing.T) {
	stdout, stderr, code := execForOutput(t, "if nosuchfunc(1) { echo body }\necho next $?")
	if stdout != "next 1\n" || !strings.Contains(stderr, "if: ") || code != 0 {
		t.Fatalf("stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
}

func TestKill_BackgroundProcessByPID_WaitReturnsSignalStatus(t *testing.T) {
	stdout, stderr, code := execForOutput(t, "sleep 30 &\nkill $!\nwait $!\necho $?")
	if stdout != "143\n" || code != 0 {
		t.Fatalf("stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
}

func TestDisown_BackgroundJob_RemovesItFromJobList(t *testing.T) {
	stdout, stderr, code := execForOutput(t, "sleep 1 >/dev/null 2>&1 &\ndisown\njobs\nwait\necho end")
	if stdout != "end\n" || code != 0 {
		t.Fatalf("stdout = %q, stderr = %q, code = %d", stdout, stderr, code)
	}
}
