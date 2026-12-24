package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	maxKeptResults     = 20
	maxKeptResultBytes = 64 << 20
)

type keptResult struct {
	id      int
	at      time.Time
	command string
	table   *table.Table
	bytes   int64
}

// keptResults never changes entries in place, so a copy of the struct is a snapshot.
type keptResults struct {
	entries []keptResult
	lastID  int
	listing *table.Table
}

func (k *keptResults) record(command string, tbl *table.Table, limitBytes int64) {
	if k.contains(tbl) {
		return
	}
	k.lastID++
	added := keptResult{id: k.lastID, at: time.Now(), command: command, table: tbl, bytes: tbl.SizeBytes()}
	entries := append(append(make([]keptResult, 0, len(k.entries)+1), k.entries...), added)
	var total int64
	for _, entry := range entries {
		total += entry.bytes
	}
	for len(entries) > 1 && (len(entries) > maxKeptResults || total > limitBytes) {
		total -= entries[0].bytes
		entries = entries[1:]
	}
	k.entries = append([]keptResult(nil), entries...)
}

func (k *keptResults) contains(tbl *table.Table) bool {
	for _, entry := range k.entries {
		if entry.table == tbl {
			return true
		}
	}
	return false
}

func (k *keptResults) find(id int) (*table.Table, bool) {
	for _, entry := range k.entries {
		if entry.id == id {
			return entry.table, true
		}
	}
	return nil, false
}

func resultID(name string) (id int, ok bool) {
	digits := strings.TrimPrefix(name, "_")
	if digits == name || digits == "" || digits[0] < '1' || digits[0] > '9' {
		return 0, false
	}
	id, err := strconv.Atoi(digits)
	return id, err == nil
}

func (s *Session) rememberResult(src string, tbl *table.Table) {
	if tbl == s.results.listing {
		return
	}
	command := ""
	if s.opts.DescribeCommand != nil {
		command = s.opts.DescribeCommand(src)
	}
	s.results.record(command, tbl, maxKeptResultBytes)
	s.lastTable = tbl
}

func (s *Session) missingResult(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := s.results.entries
	if len(entries) == 0 {
		return fmt.Errorf("$_%d: no results are kept", id)
	}
	return fmt.Errorf("$_%d: not kept (available: $_%d to $_%d)", id, entries[0].id, entries[len(entries)-1].id)
}

var resultsSchema = rowSchema[keptResult]{
	strColumn("ref", func(r keptResult) string { return "$_" + strconv.Itoa(r.id) }),
	i64Column("at", table.UnitTimestamp, func(r keptResult) int64 { return r.at.UnixNano() }),
	i64Column("rows", table.UnitNone, func(r keptResult) int64 { return int64(r.table.RowCount()) }),
	i64Column("size", table.UnitBytes, func(r keptResult) int64 { return r.bytes }),
	strColumn("command", func(r keptResult) string { return r.command }),
}

func runResults(_ context.Context, s *Session, call builtinCall) builtinResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case len(call.args) == 0:
		s.results.listing = resultsSchema.build(s.results.entries)
		return tableOrError(s.results.listing, nil)
	case call.args[0] == "clear":
		s.results.entries, s.lastTable = nil, nil
		return exitStatus(0)
	}
	return failed(fmt.Errorf("results: unknown action %q (use clear)", call.args[0]))
}

func runKeep(_ context.Context, _ *Session, call builtinCall) builtinResult {
	if call.input != nil {
		return tableOrError(call.input, nil)
	}
	if call.stdin == nil {
		return failed(errors.New("keep: needs piped input"))
	}
	output := &keptOutput{screen: call.stdout, limit: maxKeptOutputBytes}
	if _, err := io.Copy(output, call.stdin); err != nil {
		return failed(fmt.Errorf("keep: %w", err))
	}
	return builtinResult{table: output.finish(), printed: true}
}
