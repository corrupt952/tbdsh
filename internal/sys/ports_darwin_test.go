package sys

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeLsofScript(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lsof"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func fakeLsof(t *testing.T, ending string) {
	t.Helper()
	fakeLsofScript(t, "echo 'COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME'\n"+
		"echo 'srv 10 me 3u IPv4 0x1 0t0 TCP 127.0.0.1:8080 (LISTEN)'\n"+
		ending)
}

func TestListPorts_LsofFindsNoSocket_ReturnsEmptyList(t *testing.T) {
	fakeLsofScript(t, "exit 1")
	ports, err := ListPorts(context.Background(), true)
	if err != nil || len(ports) != 0 {
		t.Fatalf("ports=%+v err=%v, want an empty list", ports, err)
	}
}

func TestListPorts_LsofFailsWithMessage_ReturnsErrorWithMessage(t *testing.T) {
	fakeLsofScript(t, "echo 'lsof: no more memory' >&2\nexit 1")
	_, err := ListPorts(context.Background(), true)
	if err == nil || !strings.Contains(err.Error(), "lsof: no more memory") {
		t.Fatalf("err = %v, want the message lsof wrote to stderr", err)
	}
}

func TestListPorts_LsofKilledMidOutput_ReturnsError(t *testing.T) {
	fakeLsof(t, "kill -9 $$")
	ports, err := ListPorts(context.Background(), true)
	if err == nil {
		t.Fatalf("got %d ports and no error from a killed lsof", len(ports))
	}
}

func TestListPorts_LsofExitsOneWithOutput_ReturnsPorts(t *testing.T) {
	fakeLsof(t, "exit 1")
	ports, err := ListPorts(context.Background(), true)
	if err != nil || len(ports) != 1 || ports[0].LocalPort != 8080 {
		t.Fatalf("ports=%+v err=%v", ports, err)
	}
}
