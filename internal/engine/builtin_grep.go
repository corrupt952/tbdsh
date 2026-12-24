package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"syscall"

	"github.com/corrupt952/tbdsh/internal/sys"
	"github.com/corrupt952/tbdsh/internal/table"
)

const maxGrepLineBytes = 4 << 20

var grepSchema = rowSchema[sys.GrepMatch]{
	strColumn("path", func(m sys.GrepMatch) string { return m.Path }),
	i64Column("line_no", table.UnitNone, func(m sys.GrepMatch) int64 { return m.LineNo }),
	strColumn("line", func(m sys.GrepMatch) string { return m.Line }),
}

var grepBuiltins = []builtinSpec{
	{
		name:     "grep",
		category: categorySource,
		summary:  "search files, or filter piped rows and lines",
		input:    pipeTableOrText,
		flags:    takesRawArguments,
		readOnly: func(name string, args []string) string {
			if query, err := parseGrepArgs(args); err == nil && query.externalFlag != "" {
				return "external " + name + " " + query.externalFlag
			}
			return ""
		},
		columns: grepSchema.columns(),
		run:     runGrep,
	},
}

type grepQuery struct {
	ignoreCase   bool
	invert       bool
	fixed        bool
	lineNumbers  bool
	recursive    bool
	maxMatches   int
	pattern      string
	paths        []string
	externalFlag string
}

func parseGrepArgs(args []string) (grepQuery, error) {
	var q grepQuery
	flags := newFlagSet("grep")
	flags.toggle(&q.ignoreCase, "-i")
	flags.toggle(&q.invert, "-v")
	flags.toggle(&q.lineNumbers, "-n")
	flags.toggle(&q.recursive, "-r", "-R")
	flags.call(func() { q.fixed = true }, "-F")
	flags.call(func() { q.fixed = false }, "-E")
	flags.integer(&q.maxMatches, 0, "--max")
	flags.onUnknown = func(flag string) error {
		q.externalFlag = flag
		return nil
	}
	operands, err := flags.parse(args)
	if err != nil || q.externalFlag != "" {
		return q, err
	}
	if len(operands) == 0 {
		return q, errors.New("grep: usage: grep [-EFinrv] [--max N] <pattern> [paths...]")
	}
	q.pattern, q.paths = operands[0], operands[1:]
	return q, nil
}

func runGrep(ctx context.Context, s *Session, call builtinCall) builtinResult {
	q, err := parseGrepArgs(call.args)
	if err != nil {
		return failure(2, err)
	}
	if q.externalFlag != "" {
		return runInstalledCommand(ctx, s, "grep", call.args, call)
	}
	matches, err := q.matcher()
	if err != nil {
		return failure(2, err)
	}
	switch {
	case len(q.paths) > 0 || q.recursive:
		found, err := q.searchFiles(ctx, s, matches)
		if err != nil {
			return failure(2, err)
		}
		return builtinResult{table: grepSchema.build(found), code: grepExitCode(len(found))}
	case call.input != nil:
		return q.filterTable(call.input, matches)
	default:
		return q.filterLines(call.stdin, call.stdout, matches)
	}
}

func failure(code int, err error) builtinResult {
	return builtinResult{code: code, err: err}
}

func (q grepQuery) expression() string {
	expr := q.pattern
	if q.fixed {
		expr = regexp.QuoteMeta(expr)
	}
	if q.ignoreCase {
		expr = "(?i)" + expr
	}
	return expr
}

func (q grepQuery) matcher() (func(string) bool, error) {
	re, err := regexp.Compile(q.expression())
	if err != nil {
		return nil, fmt.Errorf("grep: invalid pattern %q: %w", q.pattern, err)
	}
	return re.MatchString, nil
}

func (q grepQuery) reachedLimit(found int) bool {
	return q.maxMatches > 0 && found >= q.maxMatches
}

func (q grepQuery) searchFiles(ctx context.Context, s *Session, matches func(string) bool) ([]sys.GrepMatch, error) {
	paths := make([]string, 0, len(q.paths))
	for _, path := range q.paths {
		paths = append(paths, s.resolvePath(path))
	}
	if len(paths) == 0 {
		paths = []string{s.Cwd()}
	}
	expr, limit := q.expression(), q.maxMatches
	if q.invert {
		expr, limit = "", 0
	}
	found, err := sys.GrepFiles(ctx, expr, paths, q.recursive, false, limit)
	if err != nil {
		return nil, fmt.Errorf("grep: %w", err)
	}
	if q.invert {
		found = q.withoutMatches(found, matches)
	}
	return found, nil
}

func (q grepQuery) withoutMatches(lines []sys.GrepMatch, matches func(string) bool) []sys.GrepMatch {
	var kept []sys.GrepMatch
	for _, line := range lines {
		if q.reachedLimit(len(kept)) {
			break
		}
		if !matches(line.Line) {
			kept = append(kept, line)
		}
	}
	return kept
}

func (q grepQuery) filterTable(input *table.Table, matches func(string) bool) builtinResult {
	if q.lineNumbers && input.FindCol("line_no") >= 0 {
		return failure(2, errors.New("grep: -n: the piped table already has a line_no column"))
	}
	var rows []int
	for r := 0; r < input.RowCount() && !q.reachedLimit(len(rows)); r++ {
		if rowMatches(input, r, matches) != q.invert {
			rows = append(rows, r)
		}
	}
	out := input.Materialize(rows)
	if q.lineNumbers {
		out = withRowNumbers(out, rows)
	}
	return builtinResult{table: out, code: grepExitCode(len(rows))}
}

func rowMatches(tbl *table.Table, row int, matches func(string) bool) bool {
	for c := range tbl.Cols {
		col := &tbl.Cols[c]
		if matches(col.CellRawString(row)) || matches(col.CellDisplayString(row)) {
			return true
		}
	}
	return false
}

func withRowNumbers(tbl *table.Table, rows []int) *table.Table {
	out := table.New()
	numbers := out.AddCol("line_no", table.ColI64)
	for _, r := range rows {
		numbers.PushI64(int64(r) + 1)
	}
	out.Cols = append(out.Cols, tbl.Cols...)
	return out
}

func (q grepQuery) filterLines(stdin io.Reader, stdout io.Writer, matches func(string) bool) builtinResult {
	if stdin == nil {
		return exitStatus(1)
	}
	res, _ := q.copyMatchingLines(stdin, stdout, matches)
	return res
}

func (q grepQuery) copyMatchingLines(in io.Reader, out io.Writer, matches func(string) bool) (res builtinResult, readAll bool) {
	buffered := bufio.NewWriterSize(out, 64*1024)
	scanner := bufio.NewScanner(flushingReader{r: in, pending: buffered})
	scanner.Buffer(make([]byte, 0, 64*1024), maxGrepLineBytes)
	found := 0
	for lineNo := 1; !q.reachedLimit(found) && scanner.Scan(); lineNo++ {
		line := scanner.Text()
		if matches(line) == q.invert {
			continue
		}
		found++
		if q.lineNumbers {
			fmt.Fprintf(buffered, "%d:%s\n", lineNo, line)
		} else {
			fmt.Fprintln(buffered, line)
		}
	}
	err := buffered.Flush()
	if err == nil {
		err = scanner.Err()
	}
	if err != nil && !errors.Is(err, syscall.EPIPE) {
		return failure(2, fmt.Errorf("grep: %w", err)), false
	}
	return exitStatus(grepExitCode(found)), err == nil && !q.reachedLimit(found)
}

type flushingReader struct {
	r       io.Reader
	pending *bufio.Writer
}

func (f flushingReader) Read(p []byte) (int, error) {
	if err := f.pending.Flush(); err != nil {
		return 0, err
	}
	return f.r.Read(p)
}

func grepExitCode(found int) int {
	if found > 0 {
		return 0
	}
	return 1
}
