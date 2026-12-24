package sys

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const psHelperEnv = "TBDSH_SYS_PS_HELPER"

func TestPSHelperProcess(t *testing.T) {
	if os.Getenv(psHelperEnv) != "1" {
		return
	}
	time.Sleep(30 * time.Second)
}

func findProc(t *testing.T, pid int) ProcInfo {
	t.Helper()
	procs, err := ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("ListProcesses failed: %v", err)
	}
	for _, p := range procs {
		if p.PID == int64(pid) {
			return p
		}
	}
	t.Fatalf("pid %d not found in %d processes", pid, len(procs))
	return ProcInfo{}
}

func copyTestBinary(t *testing.T, name string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	path := filepath.Join(t.TempDir(), name)
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListProcesses_NameWithSpaces_SplitsNameFromArgs(t *testing.T) {
	const name = "tbd sys helper"
	path := copyTestBinary(t, name)
	cmd := exec.Command(path, "-test.run=^TestPSHelperProcess$", "two  spaces")
	cmd.Env = append(os.Environ(), psHelperEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	p := findProc(t, cmd.Process.Pid)
	if p.Command != name {
		t.Errorf("Command = %q, want %q", p.Command, name)
	}
	if want := path + " -test.run=^TestPSHelperProcess$ two  spaces"; p.Args != want {
		t.Errorf("Args = %q, want %q", p.Args, want)
	}
}

func TestListProcesses_OwnMultithreadedProcess_ReportsThreadCount(t *testing.T) {
	p := findProc(t, os.Getpid())
	if p.Threads < 2 {
		t.Fatalf("Threads = %d, want the Go runtime's thread count (>= 2)", p.Threads)
	}
}
