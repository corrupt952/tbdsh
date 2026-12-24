package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/corrupt952/tbdsh/internal/sys"
	"github.com/corrupt952/tbdsh/internal/table"
)

var duSchema = rowSchema[sys.DUEntry]{
	strColumn("path", func(e sys.DUEntry) string { return e.Path }),
	i64Column("disk_bytes", table.UnitBytes, func(e sys.DUEntry) int64 { return e.DiskBytes }),
	i64Column("apparent_bytes", table.UnitBytes, func(e sys.DUEntry) int64 { return e.ApparentBytes }),
	i64Column("files", table.UnitNone, func(e sys.DUEntry) int64 { return e.Files }),
	i64Column("dirs", table.UnitNone, func(e sys.DUEntry) int64 { return e.Dirs }),
	i64Column("depth", table.UnitNone, func(e sys.DUEntry) int64 { return int64(e.Depth) }),
}

var dfSchema = rowSchema[sys.DFEntry]{
	strColumn("filesystem", func(e sys.DFEntry) string { return e.Filesystem }),
	strColumn("fstype", func(e sys.DFEntry) string { return e.FSType }),
	strColumn("mount", func(e sys.DFEntry) string { return e.Mount }),
	i64Column("total_bytes", table.UnitBytes, func(e sys.DFEntry) int64 { return e.TotalBytes }),
	i64Column("used_bytes", table.UnitBytes, func(e sys.DFEntry) int64 { return e.UsedBytes }),
	i64Column("avail_bytes", table.UnitBytes, func(e sys.DFEntry) int64 { return e.AvailBytes }),
	f64Column("use_pct", func(e sys.DFEntry) float64 { return e.UsePct }),
}

var lsSchema = rowSchema[sys.FileEntry]{
	strColumn("name", func(e sys.FileEntry) string { return e.Name }),
	strColumn("path", func(e sys.FileEntry) string { return e.Path }),
	strColumn("kind", func(e sys.FileEntry) string { return e.Kind }),
	i64Column("size", table.UnitBytes, func(e sys.FileEntry) int64 { return e.Size }),
	strColumn("mode", func(e sys.FileEntry) string { return e.Mode }),
	strColumn("mtime", func(e sys.FileEntry) string {
		return time.Unix(e.Mtime, 0).Format("2006-01-02 15:04:05")
	}),
}

var filesystemBuiltins = []builtinSpec{
	{
		name:     "du",
		category: categorySource,
		summary:  "disk usage per directory",
		readOnly: readOnlyAllowed,
		flags:    parsesFlags,
		completions: hintedValues{
			{"-d", "max depth"},
			{"--depth", "max depth"},
			{"-s", "summarize"},
			{"--summarize", "summarize"},
			{"-a", "all depths"},
			{"-x", "one file system"},
			{"--workers", "parallel workers"},
			{"--exclude", "exclude pattern"},
		},
		columns:   duSchema.columns(),
		installed: whenUnsupported(parses(parseDiskUsageArgs)),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrError(s.diskUsage(ctx, call.args))
		},
	},
	{
		name:      "df",
		category:  categorySource,
		summary:   "free space per filesystem",
		readOnly:  readOnlyAllowed,
		flags:     parsesFlags,
		columns:   dfSchema.columns(),
		installed: whenUnsupported(parses(parseDiskFreeArgs)),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrError(s.diskFree(call.args))
		},
	},
	{
		name:      "ls",
		aliases:   []string{"fs"},
		category:  categorySource,
		summary:   "list files",
		readOnly:  readOnlyAllowed,
		flags:     parsesFlags,
		columns:   lsSchema.columns(),
		installed: whenUnsupported(parses(parseListArgs)),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrError(s.listFiles(ctx, call.args))
		},
	},
	{
		name:      "open",
		aliases:   []string{"read"},
		category:  categorySource,
		summary:   "read a data file as a table",
		readOnly:  readOnlyAllowed,
		operands:  atMost(1),
		installed: opensOutsideShell,
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			if len(call.args) < 1 {
				return failed(fmt.Errorf("%s: missing file path", call.name))
			}
			return tableOrError(s.openFileAsTable(call.args[0]))
		},
	},
}

type diskUsageRequest struct {
	options sys.DUOptions
	paths   []string
}

func parseDiskUsageArgs(args []string) (diskUsageRequest, error) {
	var req diskUsageRequest
	opts := &req.options
	flags := newFlagSet("du")
	flags.withoutEffect("-h")
	flags.integer(&opts.MaxDepth, 0, "-d", "--depth")
	flags.call(func() { opts.MaxDepth = 0 }, "-a", "--all")
	flags.toggle(&opts.Summarize, "-s", "--summarize")
	flags.toggle(&opts.OneFileSystem, "-x", "--one-file-system")
	flags.integer(&opts.Workers, 0, "--workers")
	flags.value(func(pattern string) error {
		opts.Exclude = append(opts.Exclude, pattern)
		return nil
	}, "--exclude")
	var err error
	req.paths, err = flags.parse(args)
	return req, err
}

func (s *Session) diskUsage(ctx context.Context, args []string) (*table.Table, error) {
	req, err := parseDiskUsageArgs(args)
	if err != nil {
		return nil, err
	}
	if len(req.paths) == 0 {
		req.paths = []string{"."}
	}
	var entries []sys.DUEntry
	for _, path := range req.paths {
		found, err := sys.DiskUsage(ctx, s.resolvePath(path), req.options)
		if err != nil {
			return nil, fmt.Errorf("du: %s: %w", path, err)
		}
		entries = append(entries, found...)
	}
	return duSchema.build(entries), nil
}

func parseDiskFreeArgs(args []string) (paths []string, err error) {
	flags := newFlagSet("df")
	flags.withoutEffect("-h")
	return flags.parse(args)
}

func (s *Session) diskFree(args []string) (*table.Table, error) {
	paths, err := parseDiskFreeArgs(args)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		entries, err := sys.DiskFreeAll()
		if err != nil {
			return nil, fmt.Errorf("df: %w", err)
		}
		return dfSchema.build(entries), nil
	}
	entries := make([]sys.DFEntry, 0, len(paths))
	for _, path := range paths {
		entry, err := sys.DiskFreePath(s.resolvePath(path))
		if err != nil {
			return nil, fmt.Errorf("df: %s: %w", path, err)
		}
		entries = append(entries, entry)
	}
	return dfSchema.build(entries), nil
}

type listRequest struct {
	showHidden bool
	recursive  bool
	paths      []string
}

func parseListArgs(args []string) (listRequest, error) {
	var req listRequest
	flags := newFlagSet("ls")
	flags.withoutEffect("-l", "-h", "-1")
	flags.toggle(&req.showHidden, "-a", "-A", "--all")
	flags.toggle(&req.recursive, "-r", "-R", "--recursive")
	var err error
	req.paths, err = flags.parse(args)
	return req, err
}

func (s *Session) listFiles(ctx context.Context, args []string) (*table.Table, error) {
	req, err := parseListArgs(args)
	if err != nil {
		return nil, err
	}
	if len(req.paths) == 0 {
		req.paths = []string{"."}
	}
	var entries []sys.FileEntry
	for _, path := range req.paths {
		found, err := sys.ListFiles(ctx, s.resolvePath(path), req.recursive, req.showHidden)
		if err != nil {
			return nil, fmt.Errorf("ls: %w", err)
		}
		entries = append(entries, found...)
	}
	return lsSchema.build(entries), nil
}
