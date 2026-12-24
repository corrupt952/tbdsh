package engine

import (
	"bytes"
	"context"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

type textParser func(data []byte) (*table.Table, error)

var parserBuiltins = []builtinSpec{
	textParserBuiltin("from-csv", "parse CSV input", parseCSV),
	textParserBuiltin("from-json", "parse JSON input", formats.ParseJSONTable),
	textParserBuiltin("from-ltsv", "parse LTSV input", formats.ParseLTSVTable),
	nestableParserBuiltin("from-toml", "parse TOML input", formats.ParseTOMLTable, formats.ParseTOMLTableNested),
	nestableParserBuiltin("from-yaml", "parse YAML input", formats.ParseYAMLTable, formats.ParseYAMLTableNested),
	{
		name:     "from-table",
		category: categorySource,
		summary:  "parse CLI aligned table",
		input:    pipeTableOrText,
		readOnly: readOnlyAllowed,
		flags:    acceptsFlags("--raw-headers"),
		operands: atMost(0),
		run:      runFromTable,
	},
	textParserBuiltin("lines", "one row per input line", parseLines),
}

func textParserBuiltin(name, summary string, parse textParser) builtinSpec {
	return builtinSpec{
		name:     name,
		category: categorySource,
		summary:  summary,
		input:    pipeText,
		readOnly: readOnlyAllowed,
		operands: atMost(1),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return s.parseInput(call, parse)
		},
	}
}

func nestableParserBuiltin(name, summary string, flat, nested textParser) builtinSpec {
	spec := textParserBuiltin(name, summary, flat)
	spec.flags = parsesFlags
	spec.operands = anyOperands
	spec.run = func(_ context.Context, s *Session, call builtinCall) builtinResult {
		parse := flat
		flags := newFlagSet(name)
		flags.call(func() { parse = nested }, "-n", "--nested")
		var err error
		if call.args, err = flags.parse(call.args); err != nil {
			return failed(err)
		}
		if len(call.args) > 1 {
			return failed(tooManyArguments(name))
		}
		return s.parseInput(call, parse)
	}
	return spec
}

func parseCSV(data []byte) (*table.Table, error) {
	return formats.ParseDelimited(bytes.NewReader(data), ',')
}

func parseLines(data []byte) (*table.Table, error) {
	return formats.TableFromLines(data), nil
}

func (s *Session) parseInput(call builtinCall, parse textParser) builtinResult {
	data, err := readInputBytes(call.args, call.stdin, s)
	if err != nil {
		return failed(err)
	}
	return tableOrError(parse(data))
}

func runFromTable(_ context.Context, s *Session, call builtinCall) builtinResult {
	text := ""
	if call.input == nil {
		data, err := readInputBytes(nil, call.stdin, s)
		if err != nil {
			return failed(err)
		}
		text = string(data)
	}
	return tableOrError(formats.ParseAlignedTable(call.input, text, call.args))
}
