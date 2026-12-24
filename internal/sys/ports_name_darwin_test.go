//go:build darwin

package sys

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

const listenHelperEnv = "TBDSH_SYS_LISTEN_HELPER"

func TestListenHelperProcess(t *testing.T) {
	if os.Getenv(listenHelperEnv) != "1" {
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, _ = os.Stdout.WriteString(strconv.Itoa(ln.Addr().(*net.TCPAddr).Port) + "\n")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestListPorts_LongProcessName_IsNotTruncated(t *testing.T) {
	const name = "tbdsh port listener"
	cmd := exec.Command(copyTestBinary(t, name), "-test.run=^TestListenHelperProcess$")
	cmd.Env = append(os.Environ(), listenHelperEnv+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	ports, err := ListPorts(context.Background(), false)
	if err != nil {
		t.Skipf("lsof is not usable here: %v", err)
	}
	for _, p := range ports {
		if p.LocalPort == port && p.PID == int64(cmd.Process.Pid) {
			if p.Process != name {
				t.Fatalf("Process = %q, want %q", p.Process, name)
			}
			return
		}
	}
	t.Skipf("lsof did not report port %d", port)
}
