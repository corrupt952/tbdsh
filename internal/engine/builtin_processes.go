package engine

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/corrupt952/tbdsh/internal/sys"
	"github.com/corrupt952/tbdsh/internal/table"
)

var psSchema = rowSchema[sys.ProcInfo]{
	i64Column("pid", table.UnitNone, func(p sys.ProcInfo) int64 { return p.PID }),
	i64Column("ppid", table.UnitNone, func(p sys.ProcInfo) int64 { return p.PPID }),
	strColumn("user", func(p sys.ProcInfo) string { return p.User }),
	strColumn("state", func(p sys.ProcInfo) string { return p.State }),
	f64Column("cpu_pct", func(p sys.ProcInfo) float64 { return p.CPUPct }),
	i64Column("rss_bytes", table.UnitBytes, func(p sys.ProcInfo) int64 { return p.RSSBytes }),
	i64Column("vms_bytes", table.UnitBytes, func(p sys.ProcInfo) int64 { return p.VMSBytes }),
	i64Column("elapsed", table.UnitDuration, func(p sys.ProcInfo) int64 { return p.ElapsedNS }),
	optionalI64Column("threads", table.UnitNone, func(p sys.ProcInfo) (int64, bool) { return p.Threads, p.Threads > 0 }),
	strColumn("command", func(p sys.ProcInfo) string { return p.Command }),
	strColumn("args", func(p sys.ProcInfo) string { return p.Args }),
}

var portsSchema = rowSchema[sys.PortInfo]{
	strColumn("proto", func(p sys.PortInfo) string { return p.Proto }),
	strColumn("local_addr", func(p sys.PortInfo) string { return p.LocalAddr }),
	i64Column("local_port", table.UnitNone, func(p sys.PortInfo) int64 { return p.LocalPort }),
	strColumn("remote_addr", func(p sys.PortInfo) string { return p.RemoteAddr }),
	i64Column("remote_port", table.UnitNone, func(p sys.PortInfo) int64 { return p.RemotePort }),
	strColumn("state", func(p sys.PortInfo) string { return p.State }),
	i64Column("pid", table.UnitNone, func(p sys.PortInfo) int64 { return p.PID }),
	strColumn("process", func(p sys.PortInfo) string { return p.Process }),
	i64Column("inode", table.UnitNone, func(p sys.PortInfo) int64 { return int64(p.Inode) }),
}

var processBuiltins = []builtinSpec{
	{
		name:     "ps",
		category: categorySource,
		summary:  "running processes",
		readOnly: readOnlyAllowed,
		flags:    parsesFlags,
		completions: hintedValues{
			{"--watch", "stream live updates"},
			{"--count", "number of watch frames"},
		},
		columns:   psSchema.columns(),
		installed: whenUnsupported(parses(parseProcessArgs)),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrStatus(s.builtinPS(ctx, call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "ports",
		category: categorySource,
		summary:  "listening sockets and connections",
		readOnly: readOnlyAllowed,
		flags:    parsesFlags,
		completions: hintedValues{
			{"--all", "include non-listening sockets"},
			{"--tcp", "TCP sockets only"},
			{"--udp", "UDP sockets only"},
			{"--watch", "stream live updates"},
			{"--count", "number of watch frames"},
		},
		columns: portsSchema.columns(),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrStatus(s.builtinPorts(ctx, call.args, call.stdout, call.stderr))
		},
	},
}

func buildPSTable(procs []sys.ProcInfo) *table.Table {
	return psSchema.build(procs)
}

func buildPortsTable(ports []sys.PortInfo, tcpOnly, udpOnly bool) *table.Table {
	if tcpOnly == udpOnly {
		return portsSchema.build(ports)
	}
	proto := "tcp"
	if udpOnly {
		proto = "udp"
	}
	var kept []sys.PortInfo
	for _, p := range ports {
		if strings.HasPrefix(p.Proto, proto) {
			kept = append(kept, p)
		}
	}
	return portsSchema.build(kept)
}

func (s *Session) builtinPS(ctx context.Context, args []string, stdout, stderr io.Writer) (*table.Table, int) {
	req, err := parseProcessArgs(args)
	if err != nil {
		return nil, reportFailure(stderr, err)
	}
	return s.snapshotOrWatch(ctx, req, stdout, stderr, func(ctx context.Context) (*table.Table, error) {
		procs, err := sys.ListProcesses(ctx)
		if err != nil {
			return nil, err
		}
		return buildPSTable(procs), nil
	})
}

func (s *Session) builtinPorts(ctx context.Context, args []string, stdout, stderr io.Writer) (*table.Table, int) {
	includeAll, tcpOnly, udpOnly := false, false, false
	flags := newFlagSet("ports")
	flags.toggle(&includeAll, "-a", "--all")
	flags.toggle(&tcpOnly, "--tcp")
	flags.toggle(&udpOnly, "--udp")
	req, err := parseSnapshotArgs(flags, args)
	if err != nil {
		return nil, reportFailure(stderr, err)
	}
	return s.snapshotOrWatch(ctx, req, stdout, stderr, func(ctx context.Context) (*table.Table, error) {
		ports, err := sys.ListPorts(ctx, includeAll)
		if err != nil {
			return nil, err
		}
		return buildPortsTable(ports, tcpOnly, udpOnly), nil
	})
}

type snapshotRequest struct {
	command  string
	watching bool
	schedule frameSchedule
}

func parseProcessArgs(args []string) (snapshotRequest, error) {
	return parseSnapshotArgs(newFlagSet("ps"), args)
}

func parseSnapshotArgs(flags *flagSet, args []string) (snapshotRequest, error) {
	req := snapshotRequest{command: flags.command, schedule: frameSchedule{interval: defaultWatchInterval}}
	flags.watch(&req.watching, &req.schedule.interval)
	flags.integer(&req.schedule.count, 1, "--count")
	operands, err := flags.parse(args)
	if err == nil && len(operands) > 0 {
		err = tooManyArguments(flags.command)
	}
	return req, err
}

func (s *Session) snapshotOrWatch(ctx context.Context, req snapshotRequest, stdout, stderr io.Writer, fetch func(context.Context) (*table.Table, error)) (*table.Table, int) {
	if req.watching {
		return nil, s.watchTable(ctx, req.command, req.schedule, stdout, stderr, fetch)
	}
	tbl, err := fetch(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", req.command, err)
		return nil, 1
	}
	return tbl, 0
}
