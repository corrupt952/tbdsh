package engine

import (
	"encoding/csv"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/repl"
	"github.com/corrupt952/tbdsh/internal/table"
)

const maxHeaderBytes = 4096

func (s *Session) completeColumnsForLine(before, word string) []repl.Candidate {
	if cands := matchCandidates(s.upstreamColumns(before), word); len(cands) > 0 {
		return cands
	}
	if last := s.LastTable(); last != nil {
		return matchCandidates(columnCandidates(tableColumns(last)), word)
	}
	return nil
}

func tableColumns(tbl *table.Table) []columnSpec {
	specs := make([]columnSpec, len(tbl.Cols))
	for i := range tbl.Cols {
		specs[i] = columnSpec{name: tbl.Cols[i].Name, typ: tbl.Cols[i].Type, unit: tbl.Cols[i].Unit}
	}
	return specs
}

func columnCandidates(specs []columnSpec) []repl.Candidate {
	cands := make([]repl.Candidate, len(specs))
	for i, spec := range specs {
		cands[i] = candidate(spec.name, spec.hint())
	}
	return cands
}

func (s *Session) upstreamColumns(before string) []repl.Candidate {
	lastPipe := strings.LastIndex(before, "|")
	if lastPipe < 0 {
		return nil
	}
	pipeline := before[:lastPipe]
	pipeline = pipeline[strings.LastIndexAny(pipeline, ";&")+1:]
	source, _, _ := strings.Cut(pipeline, "|")
	fields := strings.Fields(source)
	if len(fields) == 0 {
		return nil
	}
	spec, ok := builtins.find(fields[0])
	switch {
	case !ok:
		return nil
	case spec.name == "open" && len(fields) >= 2:
		return s.fileHeaderColumns(strings.Trim(fields[1], `"'`))
	default:
		return columnCandidates(spec.columns)
	}
}

func (s *Session) fileHeaderColumns(path string) []repl.Candidate {
	full := s.resolvePath(path)
	header, ok := readHeaderLine(full)
	if !ok {
		return nil
	}
	var cands []repl.Candidate
	for _, name := range headerColumnNames(header, strings.ToLower(filepath.Ext(full))) {
		if name != "" {
			cands = append(cands, candidate(name, "col"))
		}
	}
	return cands
}

func readHeaderLine(path string) (string, bool) {
	data, ok := readFileCapped(path, maxHeaderBytes)
	if !ok {
		return "", false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	return strings.TrimRight(line, "\r"), true
}

func readFileCapped(path string, maxBytes int) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)))
	return data, err == nil
}

func headerColumnNames(header, ext string) []string {
	var names []string
	switch ext {
	case ".tsv":
		for _, cell := range strings.Split(header, "\t") {
			names = append(names, strings.TrimSpace(cell))
		}
	case ".csv":
		reader := csv.NewReader(strings.NewReader(header))
		reader.LazyQuotes = true
		reader.TrimLeadingSpace = true
		cells, err := reader.Read()
		if err != nil {
			return nil
		}
		for _, cell := range cells {
			names = append(names, strings.TrimSpace(cell))
		}
	case ".ltsv":
		for _, cell := range strings.Split(header, "\t") {
			if name, _, labeled := strings.Cut(cell, ":"); labeled {
				names = append(names, name)
			}
		}
	case ".jsonl", ".ndjson":
		tbl, err := formats.ParseJSONTable([]byte(header))
		if err != nil || !strings.HasPrefix(strings.TrimSpace(header), "{") {
			return nil
		}
		for i := range tbl.Cols {
			names = append(names, tbl.Cols[i].Name)
		}
	}
	return names
}
