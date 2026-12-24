//go:build linux

package sys

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func parsePasswdMap(data []byte) map[uint32]string {
	m := make(map[uint32]string)
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		s := strings.TrimSpace(string(line))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		fields := strings.Split(s, ":")
		if len(fields) < 3 {
			continue
		}
		uid, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			continue
		}
		if _, exists := m[uint32(uid)]; !exists {
			m[uint32(uid)] = fields[0]
		}
	}
	return m
}

const userHZ = 100.0

var (
	passwdCacheMu    sync.Mutex
	passwdCacheMap   map[uint32]string
	passwdCacheMtime time.Time
)

func lookupLinuxUser(uid uint32) string {
	passwdCacheMu.Lock()
	defer passwdCacheMu.Unlock()

	st, err := os.Stat("/etc/passwd")
	if err == nil {
		if passwdCacheMap == nil || !st.ModTime().Equal(passwdCacheMtime) {
			if data, rerr := os.ReadFile("/etc/passwd"); rerr == nil {
				passwdCacheMap = parsePasswdMap(data)
				passwdCacheMtime = st.ModTime()
			}
		}
	}
	if passwdCacheMap != nil {
		if name, ok := passwdCacheMap[uid]; ok {
			return name
		}
	}
	return strconv.FormatUint(uint64(uid), 10)
}

func readLinuxUptime() float64 {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return v
}

func listProcessesImpl(ctx context.Context) ([]ProcInfo, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	uptimeSec := readLinuxUptime()
	pageSize := int64(os.Getpagesize())

	out := make([]ProcInfo, 0, len(entries))
	for _, ent := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !ent.IsDir() {
			continue
		}
		pid, err := strconv.ParseInt(ent.Name(), 10, 64)
		if err != nil || pid <= 0 {
			continue
		}
		p, ok := readLinuxProc(ent.Name(), pid, uptimeSec, pageSize)
		if !ok {
			continue
		}
		out = append(out, p)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].PID < out[j].PID
	})
	return out, nil
}

func readLinuxProc(pidStr string, pid int64, uptimeSec float64, pageSize int64) (ProcInfo, bool) {
	procDir := filepath.Join("/proc", pidStr)
	statData, err := os.ReadFile(filepath.Join(procDir, "stat"))
	if err != nil {
		return ProcInfo{}, false
	}
	p, ok := parseLinuxProcStat(statData, pid, uptimeSec, pageSize)
	if !ok {
		return ProcInfo{}, false
	}

	if statusData, err := os.ReadFile(filepath.Join(procDir, "status")); err == nil {
		applyLinuxProcStatus(&p, statusData)
	}
	if cmdData, err := os.ReadFile(filepath.Join(procDir, "cmdline")); err == nil {
		p.Args = parseLinuxCmdline(cmdData, p.Command)
	} else {
		p.Args = p.Command
	}
	return p, true
}

func parseLinuxProcStat(data []byte, pid int64, uptimeSec float64, pageSize int64) (ProcInfo, bool) {
	s := string(data)
	openIdx := strings.IndexByte(s, '(')
	closeIdx := strings.LastIndexByte(s, ')')
	if openIdx < 0 || closeIdx <= openIdx {
		return ProcInfo{}, false
	}
	comm := s[openIdx+1 : closeIdx]
	rest := strings.TrimSpace(s[closeIdx+1:])
	fields := strings.Fields(rest)
	if len(fields) < 22 {
		return ProcInfo{}, false
	}

	state := fields[0]
	ppid, _ := strconv.ParseInt(fields[1], 10, 64)
	utime, _ := strconv.ParseUint(fields[11], 10, 64)
	stime, _ := strconv.ParseUint(fields[12], 10, 64)
	threads, _ := strconv.ParseInt(fields[17], 10, 64)
	starttime, _ := strconv.ParseUint(fields[19], 10, 64)
	vsize, _ := strconv.ParseInt(fields[20], 10, 64)
	rssPages, _ := strconv.ParseInt(fields[21], 10, 64)

	elapsedSec := uptimeSec - float64(starttime)/userHZ
	if elapsedSec < 0 {
		elapsedSec = 0
	}
	var cpuPct float64
	if elapsedSec > 0 {
		totalCPU := float64(utime+stime) / userHZ
		cpuPct = (totalCPU / elapsedSec) * 100.0
	}

	return ProcInfo{
		PID:       pid,
		PPID:      ppid,
		State:     state,
		CPUPct:    cpuPct,
		RSSBytes:  rssPages * pageSize,
		VMSBytes:  vsize,
		ElapsedNS: int64(elapsedSec * 1e9),
		Threads:   threads,
		Command:   comm,
	}, true
}

func applyLinuxProcStatus(p *ProcInfo, data []byte) {
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		s := string(line)
		switch {
		case strings.HasPrefix(s, "Uid:"):
			fields := strings.Fields(s[len("Uid:"):])
			if len(fields) > 0 {
				if uid, err := strconv.ParseUint(fields[0], 10, 32); err == nil {
					p.User = lookupLinuxUser(uint32(uid))
				}
			}
		case strings.HasPrefix(s, "VmRSS:"):
			if b, ok := parseStatusKB(s[len("VmRSS:"):]); ok {
				p.RSSBytes = b
			}
		case strings.HasPrefix(s, "VmSize:"):
			if b, ok := parseStatusKB(s[len("VmSize:"):]); ok {
				p.VMSBytes = b
			}
		case strings.HasPrefix(s, "Threads:"):
			fields := strings.Fields(s[len("Threads:"):])
			if len(fields) > 0 {
				if n, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
					p.Threads = n
				}
			}
		}
	}
}

func parseStatusKB(s string) (int64, bool) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0, false
	}
	kb, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0, false
	}
	return kb * 1024, true
}

func parseLinuxCmdline(data []byte, fallback string) string {
	if len(data) == 0 {
		return fallback
	}
	trimmed := bytes.TrimRight(data, "\x00 \t\r\n")
	if len(trimmed) == 0 {
		return fallback
	}
	replaced := bytes.ReplaceAll(trimmed, []byte{0}, []byte{' '})
	return string(replaced)
}
