package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func setCompleterTimeout(t *testing.T, timeout time.Duration) {
	t.Helper()
	old := dynCompTimeout
	dynCompTimeout = timeout
	t.Cleanup(func() { dynCompTimeout = old })
}

func allowSlowCompleter(t *testing.T) {
	t.Helper()
	setCompleterTimeout(t, time.Minute)
}

func TestCompleteDynamic_CompleterNeverAnswers_GivesUpAtTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	setCompleterTimeout(t, 20*time.Millisecond)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := completionSession(t, t.TempDir())
	s.SetEnv("PATH", bin+string(os.PathListSeparator)+"/bin:/usr/bin")

	if got, handled := s.completeDynamic("kubectl", []string{"get"}, "po"); handled || len(got) != 0 {
		t.Fatalf("completeDynamic = (%+v, %v), want nothing", got, handled)
	}
}

func TestParseCobraOutput(t *testing.T) {
	out := "pods\tList pods in namespace\nservices\tList services\n:4\n"
	cands, dir, ok := parseCobraOutput(out)
	if !ok || dir != cobraDirectiveNoFileComp {
		t.Fatalf("parseCobraOutput = (%v, %d, %v)", cands, dir, ok)
	}
	if len(cands) != 2 || cands[0].Value != "pods" || cands[0].Hint != "List pods in namespace" {
		t.Fatalf("unexpected candidates: %+v", cands)
	}

	if _, _, ok := parseCobraOutput("bad\n:1\n"); ok {
		t.Fatalf("expected error directive to return ok=false")
	}

	if _, _, ok := parseCobraOutput("plain output without directive\n"); ok {
		t.Fatalf("expected missing directive to return ok=false")
	}
}

func TestParseClapOutput(t *testing.T) {
	out := "build\tCompile the current package\ntest\tRun unit tests\nbench\tRun benchmarks\n"
	cands, ok := parseClapOutput(out, "b")
	if !ok || len(cands) != 2 {
		t.Fatalf("parseClapOutput = (%+v, %v)", cands, ok)
	}
	if cands[0].Value != "build" || cands[0].Hint != "Compile the current package" || cands[1].Value != "bench" {
		t.Fatalf("unexpected clap candidates: %+v", cands)
	}
}

func TestDynamicCompletionCobraAndClap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script mock requires unix")
	}

	allowSlowCompleter(t)
	binDir := t.TempDir()
	workDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(workDir, "subA"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "fileA.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	cobraScript := `#!/bin/sh
if [ "$1" = "__complete" ]; then
  if [ "$2" = "get" ] && [ "$3" = "po" ]; then
    printf "pods\tKubernetes pods\n"
    printf "podtemplates\tPod templates\n"
    printf ":4\n"
    exit 0
  fi
  if [ "$2" = "cd-dir" ]; then
    printf ":16\n"
    exit 0
  fi
  printf "get\tDisplay resources\n"
  printf "apply\tApply manifest\n"
  printf ":4\n"
  exit 0
fi
exit 1
`
	for _, name := range []string{"kubectl", "mycobra"} {
		p := filepath.Join(binDir, name)
		if err := os.WriteFile(p, []byte(cobraScript), 0755); err != nil {
			t.Fatal(err)
		}
	}

	clapScript := `#!/bin/sh
if [ "$COMPLETE" = "fish" ] && [ "$_CLAP_COMPLETE_INDEX" = "2" ]; then
  printf "sync\tSync project environment\n"
  printf "serve\tStart dev server\n"
  printf "build\tBuild artifacts\n"
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(binDir, "myclap"), []byte(clapScript), 0755); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	s := NewSession(Options{Stdout: &out, Stderr: &errBuf})
	s.mu.Lock()
	s.cwd = workDir
	s.env["PATH"] = binDir + string(os.PathListSeparator) + s.env["PATH"]
	s.mu.Unlock()

	cands := s.Complete("kubectl get po", len("kubectl get po"))
	if len(cands) != 2 || cands[0].Value != "pods" || cands[0].Hint != "Kubernetes pods" {
		t.Fatalf("kubectl cobra completion failed: %+v", cands)
	}

	dirCands := s.Complete("kubectl cd-dir ", len("kubectl cd-dir "))
	if len(dirCands) != 1 || !strings.HasPrefix(dirCands[0].Value, "subA") {
		t.Fatalf("expected dirs-only fallback for :16, got %+v", dirCands)
	}

	ctx := context.Background()
	if res := s.Exec(ctx, "complete --cobra mycobra"); res.ExitCode != 0 {
		t.Fatalf("complete --cobra failed: %s", errBuf.String())
	}
	if res := s.Exec(ctx, "complete --clap myclap"); res.ExitCode != 0 {
		t.Fatalf("complete --clap failed: %s", errBuf.String())
	}

	out.Reset()
	if res := s.Exec(ctx, "complete -l"); res.ExitCode != 0 {
		t.Fatalf("complete -l failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "mycobra: [cobra]") || !strings.Contains(out.String(), "myclap: [clap]") {
		t.Fatalf("unexpected complete -l output: %q", out.String())
	}

	cands = s.Complete("mycobra get po", len("mycobra get po"))
	if len(cands) != 2 || cands[0].Value != "pods" {
		t.Fatalf("mycobra completion failed: %+v", cands)
	}

	cands = s.Complete("myclap run s", len("myclap run s"))
	if len(cands) != 2 || cands[0].Value != "sync" || cands[0].Hint != "Sync project environment" || cands[1].Value != "serve" {
		t.Fatalf("myclap completion failed: %+v", cands)
	}

	s.mu.Lock()
	s.env["TBDSH_DYNAMIC_COMPLETE"] = "0"
	s.mu.Unlock()
	if got, handled := s.completeDynamic("kubectl", []string{"get"}, "po"); handled || len(got) != 0 {
		t.Fatalf("expected TBDSH_DYNAMIC_COMPLETE=0 to disable dynamic completion, got (%+v, %v)", got, handled)
	}

	s.mu.Lock()
	delete(s.env, "TBDSH_DYNAMIC_COMPLETE")
	s.readOnlyDepth = 1
	s.mu.Unlock()
	if got, handled := s.completeDynamic("kubectl", []string{"get"}, "po"); handled || len(got) != 0 {
		t.Fatalf("expected sandbox --ro to block dynamic completion, got (%+v, %v)", got, handled)
	}
	s.mu.Lock()
	s.readOnlyDepth = 0
	s.mu.Unlock()

	if res := s.Exec(ctx, "complete -r myclap"); res.ExitCode != 0 {
		t.Fatalf("complete -r myclap failed: %s", errBuf.String())
	}
	if got, handled := s.completeDynamic("myclap", []string{"run"}, "s"); handled || len(got) != 0 {
		t.Fatalf("expected removed myclap not to run dynamically, got (%+v, %v)", got, handled)
	}
}
