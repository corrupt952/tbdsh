package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	rnet "github.com/corrupt952/tbdsh/internal/net"
)

func TestVersionFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{"--version"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "tbdsh 0.1.0" {
		t.Fatalf("expected 'tbdsh 0.1.0', got %q", got)
	}
}

func TestCommandFlagPipelineJSONRawStats(t *testing.T) {
	dir := t.TempDir()
	for i, name := range []string{"a", "b", "c", "d"} {
		sub := filepath.Join(dir, name)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		content := strings.Repeat("x", (i+1)*100)
		if err := os.WriteFile(filepath.Join(sub, "f.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var stdout, stderr bytes.Buffer
	cmd := "du -d 1 " + dir + " | sort disk_bytes desc | take 3"
	code := run("tbdsh", []string{"--format", "json", "--raw", "--stats", "-c", cmd}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSON lines, got %d: %q", len(lines), stdout.String())
	}
	for _, line := range lines {
		var row map[string]interface{}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("invalid JSON line %q: %v", line, err)
		}
		if _, ok := row["disk_bytes"]; !ok {
			t.Fatalf("expected disk_bytes field in row %v", row)
		}
	}

	errOut := stderr.String()
	if !strings.Contains(errOut, "[rows=3 elapsed=") {
		t.Fatalf("expected stats line in stderr, got %q", errOut)
	}
}

func TestCommandFlagExitCodesAndDollarQuestion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{"-c", "exit 7"}, strings.NewReader(""), &stdout, &stderr)
	if code != 7 {
		t.Fatalf("expected exit code 7, got %d (stderr=%s)", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run("tbdsh", []string{"-c", "test 1 = 2; echo $?"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0 after echo, got %d (stderr=%s)", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "1" {
		t.Fatalf("expected '$?' to be '1', got %q", got)
	}
}

func TestScriptFileExecution(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "hello.rsh")
	if err := os.WriteFile(scriptPath, []byte("echo from-script\nexit 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{scriptPath}, strings.NewReader(""), &stdout, &stderr)
	if code != 3 {
		t.Fatalf("expected exit 3, got %d (stderr=%s)", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "from-script" {
		t.Fatalf("expected 'from-script', got %q", got)
	}
}

func TestPipedStdinExecution(t *testing.T) {
	var stdout, stderr bytes.Buffer
	in := strings.NewReader("echo piped-ok\n")
	code := run("tbdsh", []string{"--no-config"}, in, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "piped-ok" {
		t.Fatalf("expected 'piped-ok', got %q", got)
	}
}

func TestPKISubcommands(t *testing.T) {
	dir := t.TempDir()
	caDir := filepath.Join(dir, "ca")
	certDir := filepath.Join(dir, "certs")

	var stdout, stderr bytes.Buffer
	if code := run("tbdsh", []string{"init-ca", "--out", caDir}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("init-ca failed with %d: %s", code, stderr.String())
	}
	for _, f := range []string{"ca.crt", "ca.key"} {
		if _, err := os.Stat(filepath.Join(caDir, f)); err != nil {
			t.Fatalf("expected %s to exist: %v", f, err)
		}
	}

	stdout.Reset()
	stderr.Reset()
	if code := run("tbdsh", []string{"issue-cert", "--ca-dir", caDir, "--name", "node1", "--server", "--hosts", "127.0.0.1", "--out", certDir}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("issue-cert server failed with %d: %s", code, stderr.String())
	}
	for _, f := range []string{"node1.crt", "node1.key"} {
		if _, err := os.Stat(filepath.Join(certDir, f)); err != nil {
			t.Fatalf("expected %s to exist: %v", f, err)
		}
	}

	stdout.Reset()
	stderr.Reset()
	if code := run("tbdsh", []string{"issue-lease", "--ca-dir", caDir, "--sub", "alice", "--ttl", "1h"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("issue-lease failed with %d: %s", code, stderr.String())
	}
	token := strings.TrimSpace(stdout.String())
	if token == "" {
		t.Fatal("expected non-empty lease token")
	}
	caPEM, err := os.ReadFile(filepath.Join(caDir, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := rnet.VerifyLease(caPEM, token, "node1", []string{"du"}); err != nil {
		t.Fatalf("expected generated lease to verify, got: %v", err)
	}
}

func TestScriptPositionalArgs(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "args.rsh")
	body := "echo count=$#\necho first=$1\necho second=$2\necho all=$@\n"
	if err := os.WriteFile(scriptPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{scriptPath, "alpha", "beta", "gamma"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr.String())
	}
	got := stdout.String()
	for _, want := range []string{"count=3", "first=alpha", "second=beta", "all=alpha beta gamma"} {
		if !strings.Contains(got, want) {
			t.Fatalf("script output missing %q; full output:\n%s", want, got)
		}
	}
}

func TestCommandFlagInvokesOnExitHook(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run("tbdsh", []string{"-c", "hook add on-exit \"echo goodbye-hook\""}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "goodbye-hook") {
		t.Fatalf("expected on-exit hook output 'goodbye-hook', got %q (stderr=%q)", stdout.String(), stderr.String())
	}
}
