package sys

import (
	"context"
	"net"
	"os"
	"runtime"
	"testing"
)

func TestListProcessesSelf(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("unsupported platform for live ListProcesses test")
	}
	procs, err := ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("ListProcesses failed: %v", err)
	}
	if len(procs) == 0 {
		t.Fatal("expected at least one process")
	}
	myPID := int64(os.Getpid())
	var found *ProcInfo
	for i := range procs {
		if procs[i].PID == myPID {
			found = &procs[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("did not find self PID %d in %d processes", myPID, len(procs))
	}
	if found.Command == "" {
		t.Fatalf("expected non-empty Command for self PID %d", myPID)
	}
	if found.RSSBytes <= 0 {
		t.Fatalf("expected RSSBytes > 0 for self PID %d, got %d", myPID, found.RSSBytes)
	}
	if found.Threads < 1 {
		t.Fatalf("expected Threads >= 1 for self PID %d, got %d", myPID, found.Threads)
	}
}

func TestListPortsFindsListener(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("unsupported platform for live ListPorts test")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen failed: %v", err)
	}
	defer ln.Close()

	wantPort := int64(ln.Addr().(*net.TCPAddr).Port)
	myPID := int64(os.Getpid())

	ports, err := ListPorts(context.Background(), false)
	if err != nil {
		t.Fatalf("ListPorts(false) failed: %v", err)
	}
	var matched *PortInfo
	for i := range ports {
		if ports[i].LocalPort == wantPort && (ports[i].Proto == "tcp" || ports[i].Proto == "tcp6") {
			matched = &ports[i]
			break
		}
	}
	if matched == nil {
		t.Fatalf("did not find listening port %d in ListPorts(false) (%d entries)", wantPort, len(ports))
	}
	if matched.State != "LISTEN" {
		t.Fatalf("expected state LISTEN for port %d, got %q", wantPort, matched.State)
	}
	if matched.PID != myPID {
		t.Fatalf("expected PID %d for port %d, got %d (proc=%q)", myPID, wantPort, matched.PID, matched.Process)
	}
	if matched.Process == "" {
		t.Fatalf("expected non-empty process name for port %d", wantPort)
	}
	if runtime.GOOS == "linux" && matched.Inode == 0 {
		t.Fatalf("expected non-zero inode on Linux for port %d", wantPort)
	}

	allPorts, err := ListPorts(context.Background(), true)
	if err != nil {
		t.Fatalf("ListPorts(true) failed: %v", err)
	}
	for _, p := range allPorts {
		if p.PID == myPID && p.LocalPort == wantPort && p.State == "LISTEN" {
			return
		}
	}
	t.Fatalf("ListPorts(true) lost listening port %d of pid %d (%d entries)", wantPort, myPID, len(allPorts))
}
