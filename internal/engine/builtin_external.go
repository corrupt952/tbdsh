package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

func runInstalledCommand(ctx context.Context, s *Session, name string, args []string, call builtinCall) builtinResult {
	path, err := s.lookPath(name)
	if err != nil {
		fmt.Fprintf(call.stderr, "tbdsh: command not found: %s\n", name)
		return exitStatus(127)
	}
	stdin := call.stdin
	if call.input != nil {
		if stdin, err = s.tableAsText(call.input); err != nil {
			return failed(err)
		}
	}
	command := externalCommand{
		path: path,
		args: append([]string{path}, args...),
		env:  s.buildChildEnv(nil, ctx),
		text: strings.Join(append([]string{name}, args...), " "),
	}
	code, err := s.runProcesses(ctx, []externalCommand{command}, stdio{in: stdin, out: call.stdout, err: call.stderr}, true)
	return builtinResult{code: code, printed: true, err: err}
}

func (s *Session) tableAsText(tbl *table.Table) (io.Reader, error) {
	format := s.opts.Format
	if format == "table" {
		format = "tsv"
	}
	var buf bytes.Buffer
	if err := tbl.PrintFormatted(&buf, 0, format, false, s.opts.RawUnits); err != nil {
		return nil, err
	}
	return &buf, nil
}
