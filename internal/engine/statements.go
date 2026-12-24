package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	exitSyntaxError = 2
	exitInterrupted = 130
)

type outcome struct {
	table   *table.Table
	code    int
	printed bool
	err     error
}

func outcomeOf(tbl *table.Table, code int, printed bool, err error) outcome {
	return outcome{table: tbl, code: code, printed: printed, err: err}
}

func failedOutcome(err error) outcome {
	return outcome{code: errCode(err), err: err}
}

func interrupted(ctx context.Context) outcome {
	return outcome{code: exitInterrupted, err: ctx.Err()}
}

func errCode(err error) int {
	if err != nil {
		return 1
	}
	return 0
}

func (o outcome) withError(err error) outcome {
	if err == nil || o.err != nil {
		return o
	}
	o.err = err
	if o.code == 0 {
		o.code = errCode(err)
	}
	return o
}

func (o outcome) hasUnprintedTable() bool {
	return o.table != nil && !o.printed && o.err == nil
}

func (o outcome) isLoopControl() bool {
	return errors.Is(o.err, errLoopBreak) || errors.Is(o.err, errLoopContinue)
}

func (s *Session) evalScript(ctx context.Context, src string, std stdio) outcome {
	std.out, std.err = shareableOutputs(std.out, std.err)
	prog, syntaxErr := syntax.Parse(src)
	res := s.execStatements(ctx, prog.Stmts, std)
	if syntaxErr == nil || res.isLoopControl() || s.isLeaving() || ctx.Err() != nil {
		return res
	}
	s.finishStatement(res, std)
	return outcome{code: exitSyntaxError, err: syntaxErr}
}

func (s *Session) evalScriptPrinting(ctx context.Context, src string, std stdio) outcome {
	std.out, std.err = shareableOutputs(std.out, std.err)
	res := s.evalScript(ctx, src, std)
	if res.hasUnprintedTable() {
		res = res.withError(s.printTable(std.out, res.table))
		res.printed = true
	}
	return res
}

func (s *Session) printTable(w io.Writer, tbl *table.Table) error {
	if w == s.opts.Stdout {
		return tbl.PrintFormatted(w, s.opts.MaxRows, s.opts.Format, s.opts.Interactive, s.opts.RawUnits)
	}
	return tbl.PrintFormatted(w, 0, s.opts.Format, false, s.opts.RawUnits)
}

func (s *Session) finishStatement(res outcome, std stdio) {
	if res.isLoopControl() {
		return
	}
	err := res.err
	if res.hasUnprintedTable() {
		err = s.printTable(std.out, res.table)
	}
	if err != nil {
		fmt.Fprintf(std.err, "tbdsh: %v\n", err)
	}
}

func (s *Session) isLeaving() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flow != flowNone
}

func (s *Session) setLastExitCode(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastExitCode = code
}

func (s *Session) execStatements(ctx context.Context, stmts []syntax.Stmt, std stdio) outcome {
	var last outcome
	for i, stmt := range stmts {
		if ctx.Err() != nil {
			return interrupted(ctx)
		}
		if s.isLeaving() {
			return last
		}
		if i > 0 {
			s.finishStatement(last, std)
		}
		last = s.execStatement(ctx, stmt, std)
		s.setLastExitCode(last.code)
		if last.isLoopControl() {
			return last
		}
	}
	return last
}

func (s *Session) execStatement(ctx context.Context, stmt syntax.Stmt, std stdio) outcome {
	switch n := stmt.(type) {
	case *syntax.PipelineStmt:
		return s.execPipeline(ctx, n.Pipeline, std)
	case *syntax.ListStmt:
		return s.execList(ctx, n, std)
	case *syntax.IfStmt:
		return s.execIf(ctx, n, std)
	case *syntax.WhileStmt:
		return s.execWhile(ctx, n, std)
	case *syntax.ForStmt:
		return s.execFor(ctx, n, std)
	case *syntax.TryStmt:
		return s.execTry(ctx, n, std)
	case *syntax.SandboxStmt:
		return s.execSandbox(ctx, n, std)
	case *syntax.LetStmt:
		return s.execLet(ctx, n, std)
	case *syntax.ExportStmt:
		return s.execExport(ctx, n, std)
	case *syntax.AliasStmt:
		return s.execAlias(ctx, n, std)
	case *syntax.FnStmt:
		s.mu.Lock()
		defer s.mu.Unlock()
		s.ownFuncs()
		s.funcs[n.Name] = &userFunc{params: n.Params, body: n.Body}
		return outcome{printed: true}
	}
	return failedOutcome(fmt.Errorf("unsupported statement %T", stmt))
}

func (s *Session) execList(ctx context.Context, n *syntax.ListStmt, std stdio) outcome {
	left := s.execStatement(ctx, n.Left, std)
	s.setLastExitCode(left.code)
	if left.isLoopControl() || s.isLeaving() || (n.Op == "&&") != (left.code == 0) {
		return left
	}
	if left.hasUnprintedTable() {
		s.finishStatement(left, std)
	}
	return s.execStatement(ctx, n.Right, std)
}

func (s *Session) evalCondition(ctx context.Context, cond syntax.Condition, std stdio) (bool, error) {
	if cond.Command != nil {
		res := s.execStatement(ctx, cond.Command, std)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		s.finishStatement(outcome{err: res.err}, std)
		return res.code == 0 && res.err == nil, nil
	}
	value, err := newExprEnv(nil, s).evalRow(cond.Expr, -1)
	return value.isTruthy(), err
}

func conditionFailed(ctx context.Context, keyword string, err error) outcome {
	if ctx.Err() != nil {
		return interrupted(ctx)
	}
	return failedOutcome(fmt.Errorf("%s: %w", keyword, err))
}

func (s *Session) execIf(ctx context.Context, n *syntax.IfStmt, std stdio) outcome {
	holds, err := s.evalCondition(ctx, n.Cond, std)
	if err != nil {
		return conditionFailed(ctx, "if", err)
	}
	if holds {
		return s.execStatements(ctx, n.Body, std)
	}
	if len(n.ElseBody) > 0 {
		return s.execStatements(ctx, n.ElseBody, std)
	}
	return outcome{printed: true}
}

func (s *Session) execWhile(ctx context.Context, n *syntax.WhileStmt, std stdio) outcome {
	last := outcome{printed: true}
	for {
		if ctx.Err() != nil {
			return interrupted(ctx)
		}
		holds, err := s.evalLoopCondition(ctx, n.Cond, &last, std)
		if err != nil {
			return conditionFailed(ctx, "while", err)
		}
		if !holds {
			return last
		}
		var stop bool
		if last, stop = s.endIteration(s.execStatements(ctx, n.Body, std)); stop {
			return last
		}
	}
}

func (s *Session) evalLoopCondition(ctx context.Context, cond syntax.Condition, last *outcome, std stdio) (bool, error) {
	if cond.Command == nil || (last.err == nil && !last.hasUnprintedTable()) {
		holds, err := s.evalCondition(ctx, cond, std)
		if holds || err != nil {
			s.finishStatement(*last, std)
		}
		return holds, err
	}
	var held captureBuffer
	holds, err := s.evalCondition(ctx, cond, stdio{in: std.in, out: &held, err: std.err})
	output := held.finish(ctx)
	if holds || err != nil || len(output) > 0 {
		s.finishStatement(*last, std)
		*last = outcome{code: last.code, printed: true}
		_, _ = std.out.Write(output)
	}
	return holds, err
}

func (s *Session) execFor(ctx context.Context, n *syntax.ForStmt, std stdio) outcome {
	items, err := s.expanding(ctx, std.err, nil).fields(n.Items)
	if err != nil {
		return failedOutcome(err)
	}
	last := outcome{printed: true}
	for i, item := range items {
		if ctx.Err() != nil {
			return interrupted(ctx)
		}
		if i > 0 {
			s.finishStatement(last, std)
		}
		s.setVarInternal(n.Var, item)
		var stop bool
		if last, stop = s.endIteration(s.execStatements(ctx, n.Body, std)); stop {
			return last
		}
	}
	return last
}

func (s *Session) endIteration(res outcome) (last outcome, stop bool) {
	if res.isLoopControl() {
		return outcome{table: res.table, printed: res.printed}, errors.Is(res.err, errLoopBreak)
	}
	return res, s.isLeaving()
}

func (s *Session) execTry(ctx context.Context, n *syntax.TryStmt, std stdio) outcome {
	var held captureBuffer
	res := s.execStatements(ctx, n.Body, stdio{in: std.in, out: std.out, err: &held})
	if res.isLoopControl() || s.isLeaving() || (res.err == nil && res.code == 0) {
		held.forwardTo(std.err)
		return res
	}
	if res.hasUnprintedTable() {
		s.finishStatement(res, std)
	}
	if n.CatchVar != "" {
		s.setVarInternal(n.CatchVar, failureMessage(string(held.take()), res))
	}
	held.forwardTo(std.err)
	if n.CatchVar == "" && res.err != nil {
		s.finishStatement(res, std)
	}
	return s.execStatements(ctx, n.CatchBody, std)
}

func failureMessage(stderr string, res outcome) string {
	var lines []string
	if text := strings.TrimSpace(stderr); text != "" {
		lines = append(lines, text)
	}
	if res.err != nil {
		lines = append(lines, res.err.Error())
	}
	if len(lines) == 0 {
		return fmt.Sprintf("exit status %d", res.code)
	}
	return strings.Join(lines, "\n")
}

func (s *Session) execSandbox(ctx context.Context, n *syntax.SandboxStmt, std stdio) outcome {
	if !n.ReadOnly {
		return s.execStatements(ctx, n.Body, std)
	}
	s.changeReadOnlyDepth(1)
	defer s.changeReadOnlyDepth(-1)
	return s.execStatements(ctx, n.Body, std)
}

func (s *Session) changeReadOnlyDepth(by int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readOnlyDepth += by
}

func (s *Session) execLet(ctx context.Context, n *syntax.LetStmt, std stdio) outcome {
	var held captureBuffer
	res := s.execPipeline(ctx, n.Pipeline, stdio{in: std.in, out: &held, err: std.err})
	output := held.finish(ctx)
	if res.err != nil {
		return outcome{code: res.code, err: res.err}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownVars()
	s.ownTableVars()
	if res.table != nil {
		s.tableVars[n.Name] = res.table
		s.vars[n.Name] = fmt.Sprintf("<table %d rows>", res.table.RowCount())
	} else {
		delete(s.tableVars, n.Name)
		s.vars[n.Name] = strings.TrimRight(string(output), "\r\n")
	}
	return outcome{code: res.code, printed: true}
}

func (s *Session) execExport(ctx context.Context, n *syntax.ExportStmt, std stdio) outcome {
	for _, a := range n.Assignments {
		value, _ := s.lookupScalarVar(a.Key)
		if n.HasValue {
			var err error
			if value, err = s.expanding(ctx, std.err, nil).text(a.Value); err != nil {
				return failedOutcome(err)
			}
		}
		s.SetEnv(a.Key, value)
	}
	return outcome{printed: true}
}

func (s *Session) execAlias(ctx context.Context, n *syntax.AliasStmt, std stdio) outcome {
	value, err := s.expanding(ctx, std.err, nil).text(n.Value)
	if err != nil {
		return failedOutcome(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n.Kind == "abbr" {
		s.ownAbbrs()
		s.abbrs[n.Name] = value
	} else {
		s.ownAliases()
		s.aliases[n.Name] = value
	}
	return outcome{printed: true}
}
