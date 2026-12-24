package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

var dataFileParsers = map[string]func([]byte) (*table.Table, error){
	".csv":    delimitedBy(','),
	".tsv":    delimitedBy('\t'),
	".ltsv":   formats.ParseLTSVTable,
	".json":   formats.ParseJSONTable,
	".ndjson": formats.ParseJSONTable,
	".jsonl":  formats.ParseJSONTable,
	".toml":   formats.ParseTOMLTable,
	".yaml":   formats.ParseYAMLTable,
	".yml":    formats.ParseYAMLTable,
}

func delimitedBy(separator rune) func([]byte) (*table.Table, error) {
	return func(data []byte) (*table.Table, error) {
		return formats.ParseDelimited(bytes.NewReader(data), separator)
	}
}

func (s *Session) openFileAsTable(path string) (*table.Table, error) {
	full := s.resolvePath(path)
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	if parse := dataFileParsers[strings.ToLower(filepath.Ext(full))]; parse != nil {
		return parse(data)
	}
	return formats.TableFromLines(data), nil
}
