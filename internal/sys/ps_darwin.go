package sys

import (
	"context"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	procInfoCallPIDInfo = 2
	procPIDTaskInfo     = 4
	threadsUnknown      = 0
)

type procTaskInfo struct {
	_         [6]uint64
	_         [9]int32
	threadNum int32
	_         [2]int32
}

const psColumns = "pid=,ppid=,user=,state=,pcpu=,rss=,vsz=,etime=,args="

func listProcessesImpl(ctx context.Context) ([]ProcInfo, error) {
	out, err := exec.CommandContext(ctx, "ps", "-axo", psColumns).Output()
	if err != nil {
		return nil, err
	}
	names, err := processNames()
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(out), "\n")
	procs := make([]ProcInfo, 0, len(lines))
	for _, line := range lines {
		p, ok := parsePSLine(line)
		if !ok {
			continue
		}
		if name, found := names[p.PID]; found {
			p.Command = name
		} else if fields := strings.Fields(p.Args); len(fields) > 0 {
			p.Command = filepath.Base(fields[0])
		}
		p.Threads = threadCount(p.PID)
		procs = append(procs, p)
	}
	sort.Slice(procs, func(i, j int) bool {
		return procs[i].PID < procs[j].PID
	})
	return procs, nil
}

func parsePSLine(line string) (ProcInfo, bool) {
	var fields [8]string
	rest := line
	for i := range fields {
		rest = strings.TrimLeft(rest, " ")
		end := strings.IndexByte(rest, ' ')
		if end < 0 {
			end = len(rest)
		}
		fields[i], rest = rest[:end], rest[end:]
	}
	pid, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || fields[7] == "" {
		return ProcInfo{}, false
	}
	ppid, _ := strconv.ParseInt(fields[1], 10, 64)
	cpuPct, _ := strconv.ParseFloat(fields[4], 64)
	rssKB, _ := strconv.ParseInt(fields[5], 10, 64)
	vszKB, _ := strconv.ParseInt(fields[6], 10, 64)
	return ProcInfo{
		PID:       pid,
		PPID:      ppid,
		User:      fields[2],
		State:     fields[3],
		CPUPct:    cpuPct,
		RSSBytes:  rssKB * 1024,
		VMSBytes:  vszKB * 1024,
		ElapsedNS: parsePSDurationNS(fields[7]),
		Args:      strings.Trim(rest, " "),
	}, true
}

func processNames() (map[int64]string, error) {
	kinfo, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(kinfo))
	for i := range kinfo {
		names[int64(kinfo[i].Proc.P_pid)] = unix.ByteSliceToString(kinfo[i].Proc.P_comm[:])
	}
	return names, nil
}

func threadCount(pid int64) int64 {
	var info procTaskInfo
	size := unsafe.Sizeof(info)
	n, _, errno := unix.Syscall6(
		unix.SYS_PROC_INFO, //nolint:staticcheck
		procInfoCallPIDInfo,
		uintptr(pid),
		procPIDTaskInfo,
		0,
		uintptr(unsafe.Pointer(&info)),
		size,
	)
	if errno != 0 || n != size {
		return threadsUnknown
	}
	return int64(info.threadNum)
}

func parsePSDurationNS(s string) int64 {
	var days int64
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		days, _ = strconv.ParseInt(s[:idx], 10, 64)
		s = s[idx+1:]
	}
	parts := strings.Split(s, ":")
	var hours, mins, secs int64
	switch len(parts) {
	case 3:
		hours, _ = strconv.ParseInt(parts[0], 10, 64)
		mins, _ = strconv.ParseInt(parts[1], 10, 64)
		secs, _ = strconv.ParseInt(parts[2], 10, 64)
	case 2:
		mins, _ = strconv.ParseInt(parts[0], 10, 64)
		secs, _ = strconv.ParseInt(parts[1], 10, 64)
	case 1:
		secs, _ = strconv.ParseInt(parts[0], 10, 64)
	default:
		return 0
	}
	totalSec := days*86400 + hours*3600 + mins*60 + secs
	return totalSec * 1e9
}
