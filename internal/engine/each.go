package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/corrupt952/tbdsh/internal/table"
)

const maxEachWorkers = 32

type eachRowResult struct {
	rowIndex int
	exitCode int
	stdout   string
	stderr   string
	tbl      *table.Table
	err      error
}

var eachSchema = rowSchema[eachRowResult]{
	i64Column("row_index", table.UnitNone, func(r eachRowResult) int64 { return int64(r.rowIndex) }),
	i64Column("exit_code", table.UnitNone, func(r eachRowResult) int64 { return int64(r.exitCode) }),
	strColumn("stdout", func(r eachRowResult) string { return r.stdout }),
}

func (s *Session) cloneForRow(stdout, stderr io.Writer) *Session {
	row := s.subshell(stdio{in: strings.NewReader(""), out: stdout, err: stderr})
	row.secrets = make(map[string]string)
	row.nodes = make(map[string]nodeEntry)
	return row
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func identEnd(src string, start int) int {
	for start < len(src) && isIdentChar(src[start]) {
		start++
	}
	return start
}

func expandRowRefs(block string, columns map[string]bool) string {
	var out strings.Builder
	for i := 0; i < len(block); {
		if name, end := rowRefAt(block, i); name != "" && columns[name] {
			out.WriteString("$row_" + name)
			i = end
			continue
		}
		out.WriteByte(block[i])
		i++
	}
	return out.String()
}

func checkRowRefs(block string, tbl *table.Table) error {
	if len(tbl.Cols) == 0 {
		return nil
	}
	for i := range block {
		if name, _ := rowRefAt(block, i); name != "" && tbl.FindCol(name) < 0 {
			return fmt.Errorf("each: unknown column %q", name)
		}
	}
	return nil
}

func rowRefAt(block string, start int) (name string, end int) {
	for _, prefix := range []string{"$row.", "$it."} {
		if strings.HasPrefix(block[start:], prefix) {
			nameStart := start + len(prefix)
			end = identEnd(block, nameStart)
			return block[nameStart:end], end
		}
	}
	return "", start
}

func needsItJSON(cmd string) bool {
	if strings.Contains(cmd, "${it}") {
		return true
	}
	for rest := cmd; ; {
		idx := strings.Index(rest, "$it")
		if idx < 0 {
			return false
		}
		rest = rest[idx+len("$it"):]
		if rest == "" || (!isIdentChar(rest[0]) && rest[0] != '.') {
			return true
		}
	}
}

func eachFlags(workers *int) *flagSet {
	flags := newFlagSet("each")
	flags.stopAtOperand = true
	flags.integer(workers, 1, "-p", "--parallel")
	return flags
}

func unwrapBlock(src string) string {
	src = strings.TrimSpace(src)
	if strings.HasPrefix(src, "{") && strings.HasSuffix(src, "}") {
		return strings.TrimSpace(src[1 : len(src)-1])
	}
	return src
}

func (s *Session) opEach(ctx context.Context, tbl *table.Table, args []string, stderr io.Writer) builtinResult {
	if tbl == nil {
		return failed(errors.New("each: no input table"))
	}
	workers := 1
	words, err := eachFlags(&workers).parse(args)
	if err != nil {
		return failed(err)
	}
	block := unwrapBlock(strings.Join(words, " "))
	if block == "" {
		return failed(errors.New("each: missing command or block"))
	}
	if err := checkRowRefs(block, tbl); err != nil {
		return failed(err)
	}
	results, err := s.runPerRow(ctx, tbl, block, workers)
	code := 0
	for _, result := range results {
		if result.exitCode != 0 {
			code = 1
		}
		if _, werr := io.WriteString(stderr, result.stderr); werr != nil {
			return failed(fmt.Errorf("each: %w", werr))
		}
	}
	if err != nil {
		return failed(err)
	}
	out := eachOutput(results)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastExitCode = code
	s.lastTable = out
	return builtinResult{table: out, code: code}
}

func (s *Session) runPerRow(ctx context.Context, tbl *table.Table, block string, workers int) ([]eachRowResult, error) {
	columns := make(map[string]bool, len(tbl.Cols))
	for i := range tbl.Cols {
		columns[tbl.Cols[i].Name] = true
	}
	cmd := expandRowRefs(block, columns)
	withJSON := needsItJSON(cmd)

	results := make([]eachRowResult, tbl.RowCount())
	pending := make(chan int, len(results))
	for r := range results {
		pending <- r
	}
	close(pending)

	if workers > maxEachWorkers {
		workers = maxEachWorkers
	}
	if workers > len(results) {
		workers = len(results)
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for r := range pending {
				if ctx.Err() != nil {
					return
				}
				results[r] = s.runForRow(ctx, tbl, r, cmd, withJSON)
			}
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, result := range results {
		if result.err != nil {
			return results, result.err
		}
	}
	return results, nil
}

func (s *Session) runForRow(ctx context.Context, tbl *table.Table, row int, cmd string, withJSON bool) eachRowResult {
	var stdout, stderr bytes.Buffer
	child := s.cloneForRow(&stdout, &stderr)
	if withJSON {
		encoded, err := json.Marshal(rowValues(tbl, row))
		if err != nil {
			return eachRowResult{rowIndex: row, exitCode: 1, err: fmt.Errorf("each: %w", err)}
		}
		child.vars["it"] = string(encoded)
	}
	child.vars["row_index"] = strconv.Itoa(row)
	for i := range tbl.Cols {
		child.vars["row_"+tbl.Cols[i].Name] = tbl.Cols[i].CellRawString(row)
	}
	res := child.Exec(ctx, cmd)
	return eachRowResult{
		rowIndex: row,
		exitCode: res.ExitCode,
		stdout:   strings.TrimRight(stdout.String(), "\r\n"),
		stderr:   stderr.String(),
		tbl:      res.Table,
		err:      res.Err,
	}
}

func eachOutput(results []eachRowResult) *table.Table {
	tables := make([]*table.Table, len(results))
	for i, result := range results {
		if result.tbl == nil || len(result.tbl.Cols) == 0 || !sameColumnNames(result.tbl, results[0].tbl) {
			return eachSchema.build(results)
		}
		tables[i] = result.tbl
	}
	if len(tables) == 0 {
		return eachSchema.build(nil)
	}
	return concatTables(tables)
}

func sameColumnNames(a, b *table.Table) bool {
	if len(a.Cols) != len(b.Cols) {
		return false
	}
	for i := range a.Cols {
		if a.Cols[i].Name != b.Cols[i].Name {
			return false
		}
	}
	return true
}

func concatTables(tables []*table.Table) *table.Table {
	out := table.New()
	for ci := range tables[0].Cols {
		typ, unit := commonColumnType(tables, ci)
		dst := out.AddColWithUnit(tables[0].Cols[ci].Name, typ, unit)
		for _, tbl := range tables {
			appendConverted(dst, &tbl.Cols[ci])
		}
	}
	return out
}

func commonColumnType(tables []*table.Table, ci int) (table.ColType, table.DisplayUnit) {
	typ := tables[0].Cols[ci].Type
	var units unitSet
	for _, tbl := range tables {
		units.add(tbl.Cols[ci].Unit)
		other := tbl.Cols[ci].Type
		switch {
		case other == typ:
		case isNumericColumn(other) && isNumericColumn(typ):
			typ = table.ColF64
		default:
			typ = table.ColStr
		}
	}
	if typ == table.ColStr {
		return typ, table.UnitNone
	}
	return typ, units.common()
}

func isNumericColumn(typ table.ColType) bool {
	return typ == table.ColI64 || typ == table.ColF64
}

func appendConverted(dst, src *table.Column) {
	for r := 0; r < src.Len(); r++ {
		switch {
		case src.IsNull(r):
			dst.PushNull()
		case dst.Type == src.Type:
			appendCellCopy(dst, src, r)
		case dst.Type == table.ColF64:
			dst.PushF64(float64(src.I64[r]))
		default:
			dst.PushString(src.CellRawString(r))
		}
	}
}

func (s *Session) opEachRaw(ctx context.Context, tbl *table.Table, raw string, stderr io.Writer) builtinResult {
	var args []string
	rest := strings.TrimSpace(raw)
	for strings.HasPrefix(rest, "-") {
		flag, after := cutWord(rest)
		args = append(args, flag)
		rest = after
		if flag == "-p" || flag == "--parallel" {
			var workers string
			workers, rest = cutWord(rest)
			args = append(args, workers)
		}
	}
	if rest != "" {
		args = append(args, rest)
	}
	return s.opEach(ctx, tbl, args, stderr)
}

func cutWord(src string) (word, rest string) {
	if end := strings.IndexAny(src, " \t"); end >= 0 {
		return src[:end], strings.TrimSpace(src[end:])
	}
	return src, ""
}
