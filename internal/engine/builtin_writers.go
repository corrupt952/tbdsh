package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corrupt952/tbdsh/internal/formats"
)

const outputFileMode = 0o644

var readOnlyFormats = nameSet(".toml", ".yaml", ".yml")

var writerBuiltins = []builtinSpec{
	formatterBuiltin("to-csv", "format as CSV", "csv"),
	formatterBuiltin("to-json", "format as JSON", "json"),
	formatterBuiltin("to-ltsv", "format as LTSV", "ltsv"),
	formatterBuiltin("to-tsv", "format as TSV", "tsv"),
	formatterBuiltin("to-md", "format as Markdown", "md"),
	{
		name:     "write",
		category: categoryWriter,
		summary:  "write table to file",
		input:    pipeTable,
		readOnly: readOnlyBlocked,
		operands: atMost(1),
		run:      runWrite,
	},
	{
		name:      "tee",
		category:  categoryWriter,
		summary:   "write & pass through",
		input:     pipeTableOrText,
		installed: whenGivenText,
		readOnly:  readOnlyBlocked,
		operands:  atMost(1),
		run:       runTee,
	},
}

func formatterBuiltin(name, summary, format string) builtinSpec {
	return builtinSpec{
		name:     name,
		category: categoryWriter,
		summary:  summary,
		input:    pipeTable,
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			if call.input == nil {
				return failed(fmt.Errorf("%s: no input table", name))
			}
			rawUnits := format != "md" || s.opts.RawUnits
			err := call.input.PrintFormatted(call.stdout, 0, format, false, rawUnits)
			return builtinResult{code: errCode(err), printed: true, err: err}
		},
	}
}

func fileFormat(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json", ".ndjson", ".jsonl":
		return "json"
	case ".ltsv":
		return "ltsv"
	case ".tsv":
		return "tsv"
	case ".md":
		return "md"
	default:
		return "csv"
	}
}

func (s *Session) saveInput(call builtinCall) ([]byte, error) {
	if len(call.args) < 1 {
		return nil, fmt.Errorf("%s: missing output file path", call.name)
	}
	target := s.resolvePath(call.args[0])
	var data []byte
	var err error
	if ext := strings.ToLower(filepath.Ext(target)); call.input != nil && readOnlyFormats[ext] {
		return nil, fmt.Errorf("%s: cannot write %s files", call.name, ext)
	}
	if call.input != nil {
		data, err = formats.FormatTableBytes(call.input, fileFormat(target), true)
	} else {
		data, err = readInputBytes(nil, call.stdin, s)
	}
	if err != nil {
		return nil, err
	}
	return data, os.WriteFile(target, data, outputFileMode)
}

func runWrite(_ context.Context, s *Session, call builtinCall) builtinResult {
	if _, err := s.saveInput(call); err != nil {
		return failed(err)
	}
	return exitStatus(0)
}

func runTee(_ context.Context, s *Session, call builtinCall) builtinResult {
	data, err := s.saveInput(call)
	if err != nil {
		return failed(err)
	}
	if call.input != nil {
		return tableOrError(call.input, nil)
	}
	_, _ = call.stdout.Write(data)
	return exitStatus(0)
}
