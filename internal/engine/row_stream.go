package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	producerPause     = 100 * time.Millisecond
	producerPatience  = time.Second
	arrivalBytes      = 64 << 10
	maxBatchBytes     = 4 << 20
	maxKeptStreamRows = 100000
)

const tableFormat = "table"

var rowwiseOperators = nameSet("where", "select", "drop", "rename", "derive", "update", "parse", "split-col", "take", "skip", "grep")

var rowwiseFormats = nameSet("json", "ndjson", "jsonl", "ltsv")

var rowwiseWriters = nameSet("to-json", "to-ltsv")

type rowProducer interface {
	io.Reader
	finish(readAll bool) (interrupted bool, err error)
}

type rowSource struct {
	parse        textParser
	namesColumns bool
	accepts      func(firstLine []byte) bool
}

var linesSource = rowSource{parse: parseLines, accepts: acceptsAnyLine}

var rowSources = map[string]rowSource{
	"lines":     linesSource,
	"from-json": {parse: formats.ParseJSONTable, namesColumns: true, accepts: isJSONObject},
	"from-ltsv": {parse: formats.ParseLTSVTable, namesColumns: true, accepts: acceptsAnyLine},
}

func acceptsAnyLine([]byte) bool {
	return true
}

func isJSONObject(line []byte) bool {
	line = bytes.TrimSpace(bytes.TrimPrefix(line, []byte("\ufeff")))
	return len(line) > 0 && line[0] == '{' && json.Valid(line)
}

type rowStage struct {
	*stage
	name  string
	count int
}

type rowStream struct {
	rowSource
	stages  []rowStage
	std     stdio
	columns columnMemory
	waiting []byte
	missing error
	printer *table.StreamPrinter
	shown   []*table.Table
	rows    int
}

func (s *Session) showsRowsAsTheyArrive(std stdio) bool {
	format := s.opts.Format
	return s.opts.Interactive && std.out == s.opts.Stdout && (format == tableFormat || rowwiseFormats[format])
}

func (s *Session) planRowStream(ctx context.Context, stages []*stage, std stdio) (*rowStream, bool) {
	stream := &rowStream{rowSource: linesSource, std: std}
	for i, st := range stages {
		if !st.hasPlainArgs() {
			return nil, false
		}
		name := st.cmd.Args[0].Raw
		s.mu.Lock()
		_, isFunction := s.funcs[name]
		s.mu.Unlock()
		if isFunction || (!st.cmd.HasRawArgs() && st.expand(ctx, s, std.err) != nil) {
			return nil, false
		}
		if source, ok := rowSources[name]; ok && i == 0 && len(st.words) == 1 {
			stream.rowSource = source
			continue
		}
		row := rowStage{stage: st, name: name}
		isWriter := rowwiseWriters[name] && i == len(stages)-1 && len(st.words) == 1
		if !isWriter && !row.worksRowByRow() {
			return nil, false
		}
		stream.stages = append(stream.stages, row)
	}
	if s.opts.Format == tableFormat {
		stream.printer = table.NewStreamPrinter(std.out, true, s.opts.RawUnits)
	}
	return stream, true
}

func (st *stage) hasPlainArgs() bool {
	if st.cmd.Remote != nil || len(st.cmd.Args) == 0 || len(st.cmd.Env) > 0 || len(st.cmd.Redirects) > 0 {
		return false
	}
	return st.cmd.HasRawArgs() || st.hasPlainWords()
}

func (r *rowStage) worksRowByRow() bool {
	if !rowwiseOperators[r.name] {
		return false
	}
	switch r.name {
	case "take", "skip":
		count, err := parseRowCount(r.name, table.New(), r.words[1:])
		r.count = count
		return err == nil
	case "split-col":
		return len(r.words) > 2
	case "grep":
		query, err := parseGrepArgs(r.words[1:])
		return err == nil && query.externalFlag == "" && len(query.paths) == 0 &&
			!query.recursive && !query.lineNumbers && query.maxMatches == 0
	}
	return true
}

func (s *Session) runRowStream(ctx context.Context, producers []*stage, stream *rowStream, std stdio) (res outcome, text []byte, streamed bool) {
	commands, code, err := s.resolveProcesses(ctx, producers)
	if err != nil {
		return outcome{code: code, err: err}, nil, true
	}
	producer, err := s.startProducer(ctx, commands, std)
	if err != nil {
		return failedOutcome(err), nil, true
	}
	arrivals := newArrivals(producer)
	defer arrivals.stop()

	text, complete := arrivals.untilPause(stream.accepts)
	if !complete {
		res, complete = s.showArrivals(ctx, stream, arrivals, text)
		streamed = true
	}
	interruptedByUser, err := producer.finish(complete)
	switch {
	case ctx.Err() != nil && !streamed:
		return interrupted(ctx), nil, true
	case interruptedByUser || ctx.Err() != nil:
		s.interruptScript()
		return outcome{table: res.table, code: exitInterrupted, printed: true}, nil, true
	}
	return res.withError(err), text, streamed
}

func (s *Session) showArrivals(ctx context.Context, stream *rowStream, arrivals *arrivals, text []byte) (res outcome, complete bool) {
	for open := true; ; {
		end := bytes.LastIndexByte(text, '\n') + 1
		if !open {
			end = len(text)
		}
		if end > 0 {
			err := s.showRows(ctx, stream, text[:end])
			if err != nil {
				return stream.outcome().withError(err), false
			}
			text = text[end:]
		}
		if stream.isExhausted() {
			return stream.outcome(), false
		}
		if !open {
			return stream.outcome().withError(stream.missing), true
		}
		text, open = arrivals.next(text)
	}
}

func (s *Session) showRows(ctx context.Context, stream *rowStream, text []byte) error {
	tbl, err := stream.parseRows(text)
	if tbl == nil || err != nil {
		return err
	}
	counts := make([]int, len(stream.stages))
	for i := range stream.stages {
		counts[i] = stream.stages[i].count
	}
	out, err := s.applyRowStages(ctx, stream, tbl)
	var unknown *unknownColumnError
	if stream.namesColumns && errors.As(err, &unknown) {
		for i := range stream.stages {
			stream.stages[i].count = counts[i]
		}
		if stream.missing == nil {
			fmt.Fprintf(stream.std.err, "tbdsh: %v (waiting for a row that has it)\n", err)
			stream.waiting = append([]byte(nil), text...)
		}
		stream.missing = err
		return nil
	}
	stream.waiting, stream.missing = nil, nil
	if err != nil || out == nil {
		return err
	}
	stream.keep(out)
	if stream.printer != nil {
		return stream.printer.Print(out)
	}
	return s.printTable(stream.std.out, out)
}

func (r *rowStream) parseRows(text []byte) (*table.Table, error) {
	if len(bytes.TrimSpace(text)) == 0 && r.namesColumns {
		return nil, nil
	}
	tbl, err := r.parse(text)
	if err != nil || !r.namesColumns {
		return tbl, err
	}
	learned := r.columns.learn(tbl)
	if r.missing == nil {
		return r.columns.align(tbl), nil
	}
	r.waiting = append(r.waiting, text...)
	if !learned {
		return nil, nil
	}
	if tbl, err = r.parse(r.waiting); err != nil {
		return nil, err
	}
	return r.columns.align(tbl), nil
}

func (s *Session) applyRowStages(ctx context.Context, stream *rowStream, tbl *table.Table) (*table.Table, error) {
	for i := range stream.stages {
		st := &stream.stages[i]
		n := tbl.RowCount()
		switch st.name {
		case "take":
			if n > st.count {
				n = st.count
			}
			tbl = tbl.Slice(0, n)
			st.count -= n
			continue
		case "skip":
			if n > st.count {
				n = st.count
			}
			tbl = tbl.Slice(n, tbl.RowCount())
			st.count -= n
			continue
		}
		res := s.execCommand(ctx, st.stage, stageInput{table: tbl}, stream.std)
		if res.err != nil || res.table == nil {
			return nil, res.err
		}
		tbl = res.table
	}
	return tbl, nil
}

func (r *rowStream) isExhausted() bool {
	for _, st := range r.stages {
		if st.name == "take" && st.count == 0 {
			return true
		}
	}
	return false
}

func (r *rowStream) keep(tbl *table.Table) {
	if len(r.shown) == 1 && r.shown[0].RowCount() == 0 {
		r.shown = nil
	}
	n := tbl.RowCount()
	if n == 0 && len(r.shown) > 0 {
		return
	}
	r.shown = append(r.shown, tbl)
	r.rows += n
	for r.rows-r.shown[0].RowCount() >= maxKeptStreamRows {
		r.rows -= r.shown[0].RowCount()
		r.shown = r.shown[1:]
	}
}

func (r *rowStream) outcome() outcome {
	if len(r.shown) == 0 {
		return outcome{printed: true}
	}
	res := outcome{table: joinBatches(r.shown), printed: r.rows > 0}
	if len(r.stages) > 0 && r.stages[len(r.stages)-1].name == "grep" {
		res.code = grepExitCode(r.rows)
	}
	return res
}

func joinBatches(batches []*table.Table) *table.Table {
	sameNames := true
	for _, batch := range batches {
		sameNames = sameNames && sameColumnNames(batch, batches[0])
	}
	if sameNames {
		return concatTables(batches)
	}
	var columns columnMemory
	for _, batch := range batches {
		columns.learn(batch)
	}
	aligned := make([]*table.Table, len(batches))
	for i, batch := range batches {
		aligned[i] = columns.align(batch)
	}
	return concatTables(aligned)
}

type columnMemory struct {
	known    table.Table
	hasValue map[string]bool
}

func (m *columnMemory) learn(tbl *table.Table) (learned bool) {
	if m.hasValue == nil {
		m.hasValue = make(map[string]bool)
	}
	for i := range tbl.Cols {
		col := &tbl.Cols[i]
		ci := m.known.FindCol(col.Name)
		if ci < 0 {
			m.known.AddColWithUnit(col.Name, col.Type, col.Unit)
			ci = len(m.known.Cols) - 1
			learned = true
		}
		if !m.hasValue[col.Name] && !isAllNull(col) {
			m.known.Cols[ci] = table.Column{Name: col.Name, Type: col.Type, Unit: col.Unit}
			m.hasValue[col.Name] = true
		}
	}
	return learned
}

func (m *columnMemory) align(tbl *table.Table) *table.Table {
	out := m.known.CloneSchema()
	rows := tbl.RowCount()
	for i := range out.Cols {
		name := out.Cols[i].Name
		if ci := tbl.FindCol(name); ci >= 0 && (!m.hasValue[name] || !isAllNull(&tbl.Cols[ci])) {
			out.Cols[i] = tbl.Cols[ci]
			continue
		}
		for r := 0; r < rows; r++ {
			out.Cols[i].PushNull()
		}
	}
	return out
}

func isAllNull(col *table.Column) bool {
	for r := 0; r < col.Len(); r++ {
		if !col.IsNull(r) {
			return false
		}
	}
	return true
}
