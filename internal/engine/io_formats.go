package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

func (s *Session) openFileAsTable(path string) (*table.Table, error) {
	full := s.resolvePath(path)
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(filepath.Ext(full)) {
	case ".csv":
		return formats.ParseDelimited(bytes.NewReader(data), ',')
	case ".tsv":
		return formats.ParseDelimited(bytes.NewReader(data), '\t')
	case ".ltsv":
		return formats.ParseLTSVTable(data)
	case ".json", ".ndjson", ".jsonl":
		return formats.ParseJSONTable(data)
	case ".toml":
		return formats.ParseTOMLTable(data)
	case ".yaml", ".yml":
		return formats.ParseYAMLTable(data)
	default:
		return formats.TableFromLines(data), nil
	}
}
