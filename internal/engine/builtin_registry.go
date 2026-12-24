package engine

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/corrupt952/tbdsh/internal/repl"
	"github.com/corrupt952/tbdsh/internal/table"
)

type builtinCategory uint8

const (
	categorySource builtinCategory = iota + 1
	categoryOperator
	categoryWriter
	categoryShell
	categoryOptIn
)

var builtinCategories = []struct {
	category builtinCategory
	title    string
}{
	{categorySource, "Data sources"},
	{categoryOperator, "Relational ops"},
	{categoryWriter, "Formatters"},
	{categoryShell, "Shell builtins"},
	{categoryOptIn, "Superpowers"},
}

type pipeInput uint8

const (
	pipeNothing pipeInput = iota
	pipeTable
	pipeText
	pipeTableOrText
)

type argumentKind uint8

const (
	pathArguments argumentKind = iota
	directoryArguments
	columnArguments
)

type builtinCall struct {
	name   string
	args   []string
	input  *table.Table
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

func (c builtinCall) argText() string {
	return strings.Join(c.args, " ")
}

type builtinResult struct {
	table   *table.Table
	code    int
	printed bool
	err     error
}

type builtinFunc func(ctx context.Context, s *Session, call builtinCall) builtinResult

type readOnlyRule func(name string, args []string) (blockedAction string)

func readOnlyAllowed(string, []string) string {
	return ""
}

func readOnlyBlocked(name string, _ []string) string {
	return name
}

type operandLimit int

const anyOperands operandLimit = 0

func atMost(n int) operandLimit {
	return operandLimit(n + 1)
}

func (l operandLimit) allows(args []string) bool {
	if l == anyOperands {
		return true
	}
	operands := 0
	for _, arg := range args {
		if !looksLikeFlag(arg) {
			operands++
		}
	}
	return operands < int(l)
}

func tooManyArguments(command string) error {
	return &unsupportedUsageError{message: command + ": too many arguments"}
}

type builtinSpec struct {
	name        string
	aliases     []string
	category    builtinCategory
	summary     string
	input       pipeInput
	readOnly    readOnlyRule
	flags       flagRule
	operands    operandLimit
	arguments   argumentKind
	completions hintedValues
	columns     []columnSpec
	installed   installedRule
	run         builtinFunc
}

func (b *builtinSpec) names() []string {
	return append([]string{b.name}, b.aliases...)
}

func (b *builtinSpec) denyReadOnly(action string, stderr io.Writer) builtinResult {
	if b.category == categoryShell {
		fmt.Fprintf(stderr, "%s: blocked in read-only sandbox\n", action)
		return exitStatus(1)
	}
	return builtinResult{code: 1, err: fmt.Errorf("sandbox --ro: %s blocked in read-only scope", action)}
}

type builtinRegistry struct {
	specs  []*builtinSpec
	byName map[string]*builtinSpec
}

func newBuiltinRegistry(groups ...[]builtinSpec) builtinRegistry {
	reg := builtinRegistry{byName: make(map[string]*builtinSpec)}
	for _, group := range groups {
		for i := range group {
			spec := &group[i]
			reg.specs = append(reg.specs, spec)
			for _, name := range spec.names() {
				reg.byName[name] = spec
			}
		}
	}
	return reg
}

func (r builtinRegistry) find(name string) (*builtinSpec, bool) {
	spec, ok := r.byName[name]
	return spec, ok
}

func (r builtinRegistry) inCategory(category builtinCategory) []*builtinSpec {
	var out []*builtinSpec
	for _, spec := range r.specs {
		if spec.category == category {
			out = append(out, spec)
		}
	}
	return out
}

func (r builtinRegistry) sortedNames(include func(*builtinSpec) bool) []string {
	var names []string
	for _, spec := range r.specs {
		if include(spec) {
			names = append(names, spec.names()...)
		}
	}
	sort.Strings(names)
	return names
}

func (r builtinRegistry) pipeCandidates() []repl.Candidate {
	var cands []repl.Candidate
	for _, category := range []builtinCategory{categoryOperator, categoryWriter, categorySource} {
		for _, spec := range r.inCategory(category) {
			if spec.input == pipeNothing {
				continue
			}
			for _, name := range spec.names() {
				cands = append(cands, candidate(name, spec.summary))
			}
		}
	}
	return cands
}

var builtins builtinRegistry

func init() {
	builtins = newBuiltinRegistry(
		filesystemBuiltins,
		processBuiltins,
		watchBuiltins,
		grepBuiltins,
		httpBuiltins,
		parserBuiltins,
		operatorBuiltins,
		writerBuiltins,
		directoryBuiltins,
		environmentBuiltins,
		commandNameBuiltins,
		scriptBuiltins,
		jobBuiltins,
		conditionBuiltins,
		interactiveBuiltins,
		optInBuiltins,
	)
}

func (s *Session) builtinNamesList() []string {
	return builtins.sortedNames(func(*builtinSpec) bool { return true })
}

func (s *Session) OperatorNames() []string {
	return builtins.sortedNames(func(spec *builtinSpec) bool { return spec.input != pipeNothing })
}

func (s *Session) isBuiltin(name string) bool {
	_, ok := builtins.find(name)
	return ok
}

func isRelOpName(name string) bool {
	spec, ok := builtins.find(name)
	if !ok {
		return false
	}
	return spec.category == categoryOperator || spec.category == categoryWriter || spec.input == pipeText
}

func (s *Session) execBuiltin(ctx context.Context, name string, args []string, inTbl *table.Table, stdin io.Reader, stdout, stderr io.Writer) (*table.Table, int, bool, error) {
	spec, ok := builtins.find(name)
	if !ok {
		return nil, 127, false, fmt.Errorf("unknown builtin %q", name)
	}
	res := s.runBuiltin(ctx, spec, builtinCall{
		name:   name,
		args:   args,
		input:  inTbl,
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
	})
	return res.table, res.code, res.printed, res.err
}

func (s *Session) runBuiltin(ctx context.Context, spec *builtinSpec, call builtinCall) builtinResult {
	if s.isReadOnly() {
		if action := spec.readOnly(call.name, call.args); action != "" {
			return spec.denyReadOnly(action, call.stderr)
		}
	}
	operands, err := spec.acceptedArguments(call.name, call.args)
	if err != nil {
		return spec.refuse(err, call.stderr)
	}
	call.args = operands
	return spec.run(ctx, s, call)
}

func (b *builtinSpec) acceptedArguments(name string, args []string) (operands []string, err error) {
	operands, err = b.flags.apply(name, args)
	if err == nil && !b.operands.allows(operands) {
		err = tooManyArguments(name)
	}
	return operands, err
}

func (b *builtinSpec) refuse(err error, stderr io.Writer) builtinResult {
	if b.category == categoryShell {
		return exitStatus(reportFailure(stderr, err))
	}
	return failed(err)
}

func exitStatus(code int) builtinResult {
	return builtinResult{code: code, printed: true}
}

func failed(err error) builtinResult {
	return builtinResult{code: failureCode(err), err: err}
}

func tableOrError(tbl *table.Table, err error) builtinResult {
	return builtinResult{table: tbl, code: failureCode(err), err: err}
}

func tableOrStatus(tbl *table.Table, code int) builtinResult {
	return builtinResult{table: tbl, code: code, printed: tbl == nil}
}

func onTable(op func(*table.Table, []string) (*table.Table, error)) builtinFunc {
	return func(_ context.Context, _ *Session, call builtinCall) builtinResult {
		return tableOrError(op(call.input, call.args))
	}
}

func onTableText(op func(*Session, *table.Table, string) (*table.Table, error)) builtinFunc {
	return func(_ context.Context, s *Session, call builtinCall) builtinResult {
		return tableOrError(op(s, call.input, call.argText()))
	}
}
