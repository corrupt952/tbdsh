//go:build linux

package sys

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func tcpStateName(hexState string) string {
	switch strings.ToUpper(hexState) {
	case "01":
		return "ESTABLISHED"
	case "02":
		return "SYN_SENT"
	case "03":
		return "SYN_RECV"
	case "04":
		return "FIN_WAIT1"
	case "05":
		return "FIN_WAIT2"
	case "06":
		return "TIME_WAIT"
	case "07":
		return "CLOSE"
	case "08":
		return "CLOSE_WAIT"
	case "09":
		return "LAST_ACK"
	case "0A":
		return "LISTEN"
	case "0B":
		return "CLOSING"
	default:
		return hexState
	}
}

func decodeProcNetAddr(s string, isV6 bool) (string, int64, bool) {
	colon := strings.LastIndexByte(s, ':')
	if colon <= 0 || colon+1 >= len(s) {
		return "", 0, false
	}
	ipHex := s[:colon]
	portHex := s[colon+1:]
	port, err := strconv.ParseInt(portHex, 16, 64)
	if err != nil {
		return "", 0, false
	}
	raw, err := hex.DecodeString(ipHex)
	if err != nil {
		return "", 0, false
	}

	length := net.IPv4len
	if isV6 {
		length = net.IPv6len
	}
	if len(raw) != length {
		return "", 0, false
	}
	return ipFromLittleEndianWords(raw).String(), port, true
}

func ipFromLittleEndianWords(raw []byte) net.IP {
	ip := make(net.IP, len(raw))
	for i := 0; i < len(raw); i += 4 {
		binary.BigEndian.PutUint32(ip[i:], binary.LittleEndian.Uint32(raw[i:]))
	}
	return ip
}

func isUnspecifiedAddr(addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil {
		return addr == "0.0.0.0" || addr == "::" || addr == "*"
	}
	return ip.IsUnspecified()
}

type inodeOwner struct {
	pid  int64
	proc string
}

func buildSocketInodeMap(ctx context.Context) map[uint64]inodeOwner {
	owners := make(map[uint64]inodeOwner)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return owners
	}
	for _, ent := range entries {
		if ctx.Err() != nil {
			return owners
		}
		if !ent.IsDir() {
			continue
		}
		pidStr := ent.Name()
		pid, err := strconv.ParseInt(pidStr, 10, 64)
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join("/proc", pidStr, "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		var procName string
		procLoaded := false
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
				continue
			}
			inodeStr := target[len("socket:[") : len(target)-1]
			inode, err := strconv.ParseUint(inodeStr, 10, 64)
			if err != nil || inode == 0 {
				continue
			}
			if !procLoaded {
				procLoaded = true
				if b, rerr := os.ReadFile(filepath.Join("/proc", pidStr, "comm")); rerr == nil {
					procName = strings.TrimSpace(string(b))
				}
			}
			if _, exists := owners[inode]; !exists {
				owners[inode] = inodeOwner{pid: pid, proc: procName}
			}
		}
	}
	return owners
}

func listPortsImpl(ctx context.Context, includeAll bool) ([]PortInfo, error) {
	owners := buildSocketInodeMap(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	sources := []struct {
		path  string
		proto string
		isV6  bool
		isUDP bool
	}{
		{"/proc/net/tcp", "tcp", false, false},
		{"/proc/net/tcp6", "tcp6", true, false},
		{"/proc/net/udp", "udp", false, true},
		{"/proc/net/udp6", "udp6", true, true},
	}

	var out []PortInfo
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(src.path)
		if err != nil {
			continue
		}
		entries := parseProcNetTable(data, src.proto, src.isV6, src.isUDP, includeAll, owners)
		out = append(out, entries...)
	}

	sortPorts(out)
	return out, nil
}

func parseProcNetTable(data []byte, proto string, isV6, isUDP, includeAll bool, owners map[uint64]inodeOwner) []PortInfo {
	lines := bytes.Split(data, []byte{'\n'})
	out := make([]PortInfo, 0, len(lines))
	for i, line := range lines {
		if i == 0 {
			continue
		}
		fields := strings.Fields(string(line))
		if len(fields) < 10 {
			continue
		}
		localAddr, localPort, ok := decodeProcNetAddr(fields[1], isV6)
		if !ok {
			continue
		}
		remoteAddr, remotePort, ok := decodeProcNetAddr(fields[2], isV6)
		if !ok {
			continue
		}
		stateHex := strings.ToUpper(fields[3])
		state := tcpStateName(stateHex)
		if isUDP {
			switch stateHex {
			case "07":
				state = "UNCONN"
			case "01":
				state = "ESTABLISHED"
			}
		}

		if !includeAll {
			if isUDP {
				if !isUnspecifiedAddr(remoteAddr) || remotePort != 0 {
					continue
				}
			} else {
				if state != "LISTEN" {
					continue
				}
			}
		}

		inode, _ := strconv.ParseUint(fields[9], 10, 64)
		var pid int64
		var proc string
		if ow, ok := owners[inode]; ok {
			pid = ow.pid
			proc = ow.proc
		}

		out = append(out, PortInfo{
			Proto:      proto,
			LocalAddr:  localAddr,
			LocalPort:  localPort,
			RemoteAddr: remoteAddr,
			RemotePort: remotePort,
			State:      state,
			PID:        pid,
			Process:    proc,
			Inode:      inode,
		})
	}
	return out
}
