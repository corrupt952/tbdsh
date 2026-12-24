package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	exitCommandNotFound = 127
	exitSignalBase      = 128
)

type stage struct {
	cmd          *syntax.Command
	words        []string
	env          []syntax.Assignment
	resolvedPath string
	procSub      procSubCleanup
	expanded     bool
	err          error
}

type stageInput struct {
	table *table.Table
	piped bool
}

func (st *stage) expand(ctx context.Context, s *Session, stderr io.Writer) error {
	if st.expanded {
		return st.err
	}
	st.expanded = true
	e := s.expanding(ctx, stderr, &st.procSub)
	if st.env, st.err = e.assignments(st.cmd.Env); st.err == nil {
		st.words, st.err = e.commandWords(st.cmd.Args)
	}
	return st.err
}

func (e expander) commandWords(args []syntax.Word) ([]string, error) {
	words := make([]string, 0, len(args))
	isDoubleBracket := len(args) > 0 && args[0].Raw == "[["
	isLocal := len(args) > 0 && args[0].Raw == "local"
	for _, arg := range args {
		if isDoubleBracket || (isLocal && arg.IsAssignment()) {
			text, err := e.text(arg)
			if err != nil {
				return nil, err
			}
			words = append(words, text)
			continue
		}
		var err error
		words, err = e.appendWord(words, arg)
		if err != nil {
			return nil, err
		}
	}
	return words, nil
}

func (s *Session) execCommand(ctx context.Context, st *stage, input stageInput, std stdio) outcome {
	if st.cmd.Remote == nil && len(st.cmd.Args) == 0 && len(st.cmd.Redirects) == 0 {
		return s.assignVariables(ctx, st, std.err)
	}
	if remote := st.cmd.Remote; remote != nil {
		return s.execRemoteQuery(ctx, remote, input.table)
	}
	tbl, isTable, err := s.namedTable(st.cmd)
	if err != nil {
		return failedOutcome(err)
	}
	if !isTable && len(st.cmd.Args) > 0 {
		if err := st.expand(ctx, s, std.err); err != nil {
			st.procSub.removeAll()
			return failedOutcome(err)
		}
	}
	var redirected *redirection
	execStd := std
	if len(st.cmd.Redirects) > 0 {
		redirected, err = s.openRedirects(ctx, st.cmd.Redirects, std, &st.procSub)
		if err != nil {
			st.procSub.removeAll()
			return failedOutcome(err)
		}
		execStd = redirected.stdio
	}
	var res outcome
	switch {
	case isTable:
		res = outcome{table: tbl}
	case len(st.cmd.Args) == 0:
		res = s.assignVariables(ctx, st, std.err)
	case st.cmd.HasRawArgs():
		res = s.execRawArgs(ctx, st.cmd, input, execStd)
	case len(st.words) == 0:
		res = outcome{printed: true}
	default:
		res = s.execWords(ctx, st, input, execStd)
	}
	if redirected != nil {
		if redirected.hasOutput && res.hasUnprintedTable() {
			res = res.withError(s.printTable(redirected.out, res.table))
			res.table, res.printed = nil, true
		}
		res = res.withError(redirected.close())
	}
	if len(st.procSub.outs) > 0 {
		res = res.withError(st.procSub.runConsumers(ctx, s, std.out, std.err))
	}
	if len(st.procSub.dirs) > 0 {
		st.procSub.removeAll()
	}
	return res
}

func (s *Session) namedTable(cmd *syntax.Command) (tbl *table.Table, found bool, err error) {
	if len(cmd.Args) != 1 || !strings.HasPrefix(cmd.Args[0].Raw, "$") {
		return nil, false, nil
	}
	word := cmd.Args[0]
	if word.Raw == "$_" {
		if tbl = s.LastTable(); tbl == nil {
			return nil, false, fmt.Errorf("$_: no previous table")
		}
		return tbl, true, nil
	}
	if len(word.Parts) != 1 || word.Parts[0].Kind != syntax.PartVar {
		return nil, false, nil
	}
	name := word.Parts[0].Text
	tbl, found = s.lookupTableVar(name)
	if id, isResult := resultID(name); isResult && !found {
		if _, isSet := s.lookupScalarVar(name); !isSet {
			return nil, false, s.missingResult(id)
		}
	}
	return tbl, found, nil
}

func (s *Session) assignVariables(ctx context.Context, st *stage, stderr io.Writer) outcome {
	code := 0
	e := s.expanding(ctx, stderr, nil)
	e.cmdSubCode = &code
	for _, a := range st.cmd.Env {
		value, err := e.text(a.Value)
		if err != nil {
			return failedOutcome(err)
		}
		s.setVarInternal(a.Key, value)
	}
	return outcome{code: code, printed: true}
}

func (s *Session) execRawArgs(ctx context.Context, cmd *syntax.Command, input stageInput, std stdio) outcome {
	receivesText := input.piped || (std.in != s.opts.Stdin && std.in != os.Stdin)
	if input.table == nil && std.in != nil && receivesText {
		text, err := io.ReadAll(std.in)
		if err != nil {
			return failedOutcome(err)
		}
		input.table = formats.TableFromLines(text)
	}
	name := cmd.Args[0].Raw
	if name == "each" {
		return outcome(s.opEachRaw(ctx, input.table, cmd.RawArgs, std.err))
	}
	return outcomeOf(s.execBuiltin(ctx, name, []string{cmd.RawArgs}, input.table, std.in, std.out, std.err))
}

func (s *Session) execWords(ctx context.Context, st *stage, input stageInput, std stdio) outcome {
	name, args := st.words[0], st.words[1:]
	s.mu.Lock()
	fn, isFunction := s.funcs[name]
	s.mu.Unlock()
	if spec, ok := builtins.find(name); ok && !isFunction {
		if input.piped && spec.input == pipeTable {
			text, err := io.ReadAll(std.in)
			if err != nil {
				return failedOutcome(err)
			}
			input.table = formats.TableFromLines(text)
		}
		if len(st.env) > 0 {
			defer s.withInlineEnv(st.env)()
		}
		return outcomeOf(s.execBuiltin(ctx, name, args, input.table, std.in, std.out, std.err))
	}
	if input.table != nil {
		text, err := s.tableAsText(input.table)
		if err != nil {
			return failedOutcome(err)
		}
		std.in = text
	}
	if isFunction {
		if len(st.env) > 0 {
			defer s.withInlineEnv(st.env)()
		}
		return s.callFunc(ctx, fn, args, std)
	}
	if s.isReadOnly() {
		return failedOutcome(fmt.Errorf("sandbox --ro: external command '%s' blocked in read-only scope", name))
	}
	command, err := s.resolveExternal(ctx, st)
	if err != nil {
		fmt.Fprintf(std.err, "tbdsh: command not found: %s\n", name)
		return outcome{code: exitCommandNotFound, printed: true}
	}
	code, err := s.runProcesses(ctx, []externalCommand{command}, std, true)
	return outcome{code: code, printed: err == nil, err: err}
}

type externalCommand struct {
	path      string
	args      []string
	env       []string
	redirects []syntax.Redirect
	text      string
}

func (s *Session) resolveExternal(ctx context.Context, st *stage) (externalCommand, error) {
	path := st.resolvedPath
	if path == "" {
		var err error
		if path, err = s.lookPath(st.words[0]); err != nil {
			return externalCommand{}, err
		}
		st.resolvedPath = path
	}
	args := make([]string, len(st.words))
	args[0] = path
	copy(args[1:], st.words[1:])
	return externalCommand{
		path: path,
		args: args,
		env:  s.buildChildEnv(st.env, ctx),
		text: commandText(st.cmd),
	}, nil
}

func (s *Session) lookPath(name string) (string, error) {
	if strings.ContainsRune(name, '/') || (os.PathSeparator == '\\' && strings.ContainsRune(name, '\\')) {
		path := s.resolvePath(name)
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			return "", fmt.Errorf("not found: %s", name)
		}
		return path, nil
	}
	for _, dir := range filepath.SplitList(s.getEnv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && (info.Mode()&0o111 != 0 || os.PathSeparator == '\\') {
			return candidate, nil
		}
	}
	return exec.LookPath(name)
}

type inlineEnvSave struct {
	name       string
	envVal     string
	envExisted bool
	varVal     string
	varExisted bool
}

func (s *Session) withInlineEnv(env []syntax.Assignment) func() {
	s.mu.Lock()
	s.ownEnv()
	s.ownVars()
	saved := make([]inlineEnvSave, 0, len(env))
	for _, a := range env {
		if s.isSecret(a.Key) {
			continue
		}
		envVal, envExisted := s.env[a.Key]
		varVal, varExisted := s.vars[a.Key]
		saved = append(saved, inlineEnvSave{
			name:       a.Key,
			envVal:     envVal,
			envExisted: envExisted,
			varVal:     varVal,
			varExisted: varExisted,
		})
		s.env[a.Key] = a.Value.Raw
		delete(s.vars, a.Key)
	}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.ownEnv()
		s.ownVars()
		for i := len(saved) - 1; i >= 0; i-- {
			prev := saved[i]
			if prev.envExisted {
				s.env[prev.name] = prev.envVal
			} else {
				delete(s.env, prev.name)
			}
			if prev.varExisted {
				s.vars[prev.name] = prev.varVal
			} else {
				delete(s.vars, prev.name)
			}
		}
	}
}

type savedParam struct {
	name    string
	val     string
	existed bool
}

func (s *Session) callFunc(ctx context.Context, fn *userFunc, args []string, std stdio) outcome {
	var paramBuf [4]savedParam
	var savedParams []savedParam
	if len(fn.params) <= len(paramBuf) {
		savedParams = paramBuf[:len(fn.params)]
	} else {
		savedParams = make([]savedParam, len(fn.params))
	}

	s.mu.Lock()
	outerArgs, outerFlow := s.posArgs, s.flow
	s.posArgs, s.flow = args, flowNone
	if len(fn.params) > 0 {
		s.ownVars()
		for i, param := range fn.params {
			value, existed := s.vars[param]
			savedParams[i] = savedParam{name: param, val: value, existed: existed}
			if i < len(args) {
				s.vars[param] = args[i]
			} else {
				s.vars[param] = ""
			}
		}
	}
	s.localFrames = append(s.localFrames, nil)
	s.mu.Unlock()

	res := s.execStatements(ctx, fn.body, std)

	s.mu.Lock()
	last := len(s.localFrames) - 1
	if frame := s.localFrames[last]; len(frame) > 0 {
		s.ownVars()
		for name, before := range frame {
			if before.existed {
				s.vars[name] = before.val
			} else {
				delete(s.vars, name)
			}
		}
	}
	if len(savedParams) > 0 {
		s.ownVars()
		for i := len(savedParams) - 1; i >= 0; i-- {
			before := savedParams[i]
			if before.existed {
				s.vars[before.name] = before.val
			} else {
				delete(s.vars, before.name)
			}
		}
	}
	s.localFrames = s.localFrames[:last]
	s.posArgs = outerArgs
	if s.flow == flowReturn {
		res.code = s.returnCode
		s.flow = outerFlow
	}
	s.mu.Unlock()
	return res
}
