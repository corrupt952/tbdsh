package engine

import (
	"path/filepath"
	"strings"
)

type rowStatus uint8

const (
	rowRead rowStatus = iota
	rowWithoutColumns
	rowSkipped
	rowUnsupported
)

type fusedRowReader interface {
	readRow(line []byte, row *fusedRow) rowStatus
}

type fusedFormat interface {
	readHeader(head []byte) (header []string, bodyStart int, ok bool)
	acceptsChunk(chunk []byte) bool
	newRowReader(header []string, columns *fusedColumns) fusedRowReader
	matchesRegularTypes(rows int, sampled, observed []classSet) bool
}

func fusedFormatOf(path string) (fusedFormat, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		return fusedDelimited{delim: ','}, true
	case ".tsv":
		return fusedDelimited{delim: '\t'}, true
	case ".ndjson", ".jsonl":
		return fusedNDJSON{}, true
	case ".ltsv":
		return fusedLTSV{}, true
	}
	return nil, false
}

type headerlessFormat struct{}

func (headerlessFormat) readHeader([]byte) ([]string, int, bool) { return nil, 0, true }

func (headerlessFormat) acceptsChunk([]byte) bool { return true }

func trimCarriageReturn(line []byte) []byte {
	if len(line) > 0 && line[len(line)-1] == '\r' {
		return line[:len(line)-1]
	}
	return line
}
