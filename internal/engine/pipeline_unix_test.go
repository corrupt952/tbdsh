//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalPipeline_StderrToStdout_ReachesNextStage(t *testing.T) {
	cases := []struct {
		name       string
		script     string
		wantOut    string
		wantStderr string
	}{
		{"2>&1 into external", `sh -c 'echo e >&2' 2>&1 | cat`, "e\n", ""},
		{"2>&1 keeps write order", `sh -c 'echo a; echo b >&2; echo c' 2>&1 | cat`, "a\nb\nc\n", ""},
		{"2>&1 in middle stage", `echo x | sh -c 'cat; echo e >&2' 2>&1 | cat`, "x\ne\n", ""},
		{"2>&1 before file redirect", `sh -c 'echo o; echo e >&2' 2>&1 >/dev/null | cat`, "e\n", ""},
		{">&2 leaves next stage empty", `sh -c 'echo o' >&2 | cat`, "", "o\n"},
		{"2>&1 in last stage", `echo x | sh -c 'cat; echo e >&2' 2>&1`, "x\ne\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				got := runShell(t, "", tc.script)
				if got.stdout != tc.wantOut || got.stderr != tc.wantStderr {
					t.Fatalf("run %d: stdout=%q stderr=%q, want %q / %q", i, got.stdout, got.stderr, tc.wantOut, tc.wantStderr)
				}
			}
		})
	}
}

func TestExternalPipeline_AllOutputToFile_WritesBothStreams(t *testing.T) {
	dir := t.TempDir()
	got := runShell(t, dir, `echo x | sh -c 'cat; echo e >&2' &> all.txt`)
	if got.stdout != "" || got.stderr != "" {
		t.Fatalf("stdout=%q stderr=%q", got.stdout, got.stderr)
	}
	data, err := os.ReadFile(filepath.Join(dir, "all.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "x\ne\n" {
		t.Fatalf("got %q", data)
	}
}

func TestExternalPipeline_EndlessProducerBeforeTake_StopsAfterLimit(t *testing.T) {
	got := runShell(t, "", `yes | cat | take 2 | to-csv`)
	if got.stdout != "line\ny\ny\n" {
		t.Fatalf("got %q (stderr=%q err=%v)", got.stdout, strings.TrimSpace(got.stderr), got.result.Err)
	}
}
