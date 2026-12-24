//go:build darwin

package sys

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func listPortsImpl(ctx context.Context, includeAll bool) ([]PortInfo, error) {
	out, err := runLsof(ctx)
	if err != nil {
		return nil, err
	}
	var ports []PortInfo
	for i, line := range strings.Split(out, "\n") {
		if i == 0 {
			continue
		}
		port, connected, ok := parseLsofLine(line)
		if !ok {
			continue
		}
		if !includeAll {
			if strings.HasPrefix(port.Proto, "tcp") && port.State != "LISTEN" {
				continue
			}
			if strings.HasPrefix(port.Proto, "udp") && connected {
				continue
			}
		}
		ports = append(ports, port)
	}
	sortPorts(ports)
	return ports, nil
}

func runLsof(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "lsof", "-nP", "-i", "+c", "0").Output()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err == nil {
		return string(out), nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return "", err
	}
	message := strings.TrimSpace(string(exit.Stderr))
	foundNothing := len(out) == 0 && message == ""
	skippedSomeFiles := len(out) > 0
	if exit.ExitCode() == 1 && (foundNothing || skippedSomeFiles) {
		return string(out), nil
	}
	if message == "" {
		return "", fmt.Errorf("lsof: %w", err)
	}
	return "", fmt.Errorf("lsof: %w: %s", err, message)
}

func parseLsofLine(line string) (port PortInfo, connected, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 9 {
		return PortInfo{}, false, false
	}
	pid, _ := strconv.ParseInt(fields[1], 10, 64)
	proto := strings.ToLower(fields[7])
	if proto != "tcp" && proto != "udp" {
		return PortInfo{}, false, false
	}
	state := ""
	if len(fields) >= 10 {
		state = strings.Trim(fields[9], "()")
	}
	if proto == "udp" && state == "" {
		state = "UNCONN"
	}
	if strings.ToLower(fields[4]) == "ipv6" {
		proto += "6"
	}

	localSpec := fields[8]
	remoteSpec := ""
	if arrow := strings.Index(localSpec, "->"); arrow >= 0 {
		localSpec, remoteSpec = localSpec[:arrow], localSpec[arrow+2:]
	}
	port = PortInfo{
		Proto:      proto,
		RemoteAddr: "*",
		State:      state,
		PID:        pid,
		Process:    unescapeLsofName(fields[0]),
	}
	port.LocalAddr, port.LocalPort = splitHostPortLoose(localSpec)
	if remoteSpec != "" {
		port.RemoteAddr, port.RemotePort = splitHostPortLoose(remoteSpec)
	}
	return port, remoteSpec != "", true
}

func unescapeLsofName(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if n, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == '\\' {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func splitHostPortLoose(s string) (string, int64) {
	idx := strings.LastIndexByte(s, ':')
	if idx < 0 {
		return s, 0
	}
	host := strings.Trim(s[:idx], "[]")
	port, _ := strconv.ParseInt(s[idx+1:], 10, 64)
	return host, port
}
