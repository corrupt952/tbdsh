package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

func (s *Session) execPipeline(ctx context.Context, pl *syntax.Pipeline, std stdio) outcome {
	if !pl.Background && len(pl.Commands) == 1 {
		cmd := pl.Commands[0]
		expanded, err := s.expandAlias(cmd)
		if err != nil {
			return failedOutcome(err)
		}
		if len(expanded) == 1 {
			st := stage{cmd: expanded[0]}
			res := s.execCommand(ctx, &st, stageInput{}, std)
			return finishPipelineOutcome(res, pl.Negated)
		}
		run := &pipelineRun{negated: pl.Negated, stages: make([]*stage, len(expanded))}
		for i, c := range expanded {
			run.stages[i] = &stage{cmd: c}
		}
		return s.runPipeline(ctx, run, std)
	}
	commands, err := s.expandAliases(pl.Commands)
	if err != nil {
		return failedOutcome(err)
	}
	run := &pipelineRun{negated: pl.Negated, stages: make([]*stage, len(commands))}
	for i, cmd := range commands {
		run.stages[i] = &stage{cmd: cmd}
	}
	if pl.Background {
		return s.startBackground(ctx, run, std)
	}
	return s.runPipeline(ctx, run, std)
}

func finishPipelineOutcome(res outcome, negated bool) outcome {
	if !negated {
		return res
	}
	if res.code == 0 {
		res.code = 1
		return res
	}
	return outcome{table: res.table, printed: res.printed}
}

func (s *Session) expandAliases(commands []*syntax.Command) ([]*syntax.Command, error) {
	var out []*syntax.Command
	for _, cmd := range commands {
		expanded, err := s.expandAlias(cmd)
		if err != nil {
			return nil, err
		}
		out = append(out, expanded...)
	}
	return out, nil
}

func (s *Session) expandAlias(cmd *syntax.Command) ([]*syntax.Command, error) {
	if len(cmd.Args) == 0 {
		return []*syntax.Command{cmd}, nil
	}
	name := cmd.Args[0].Raw
	s.mu.Lock()
	var value string
	var ok bool
	if len(s.aliases) > 0 {
		value, ok = s.aliases[name]
	}
	s.mu.Unlock()
	if !ok {
		return []*syntax.Command{cmd}, nil
	}
	prog, err := syntax.Parse(value)
	if err != nil {
		return nil, fmt.Errorf("alias %s: %w", name, err)
	}
	if len(prog.Stmts) != 1 {
		return nil, fmt.Errorf("alias %s: expected one pipeline in %q", name, value)
	}
	stmt, ok := prog.Stmts[0].(*syntax.PipelineStmt)
	if !ok || stmt.Pipeline.Background || stmt.Pipeline.Negated {
		return nil, fmt.Errorf("alias %s: expected one pipeline in %q", name, value)
	}
	stages := stmt.Pipeline.Commands
	stages[0].Env = append(stages[0].Env, cmd.Env...)
	last := stages[len(stages)-1]
	if last.Remote != nil && (len(cmd.Args) > 1 || len(cmd.Redirects) > 0) {
		return nil, fmt.Errorf("alias %s: arguments cannot be added to a remote query", name)
	}
	last.Redirects = append(last.Redirects, cmd.Redirects...)
	if !last.HasRawArgs() {
		last.Args = append(last.Args, cmd.Args[1:]...)
		return stages, nil
	}
	for _, arg := range cmd.Args[1:] {
		last.RawArgs = strings.TrimSpace(last.RawArgs + " " + arg.Raw)
	}
	return stages, nil
}

func commandText(cmd *syntax.Command) string {
	var parts []string
	if cmd.Remote != nil {
		parts = append(parts, "@"+cmd.Remote.Node, strings.Join(cmd.Remote.Ops, " | "))
	}
	for _, w := range cmd.Args {
		parts = append(parts, w.Raw)
	}
	if cmd.RawArgs != "" {
		parts = append(parts, cmd.RawArgs)
	}
	return strings.Join(parts, " ")
}

type pipelineRun struct {
	stages  []*stage
	negated bool
}

func (r *pipelineRun) text() string {
	var parts []string
	for _, st := range r.stages {
		parts = append(parts, commandText(st.cmd))
	}
	return strings.Join(parts, " | ")
}

func (s *Session) runPipeline(ctx context.Context, run *pipelineRun, std stdio) outcome {
	return finishPipelineOutcome(s.runStages(ctx, run.stages, std), run.negated)
}

func (s *Session) runStages(ctx context.Context, stages []*stage, std stdio) outcome {
	var res outcome
	next := 0
	if len(stages) >= 2 {
		res, next = s.runFusedPrefix(ctx, stages)
	}
	var text []byte
	streamsRows := s.showsRowsAsTheyArrive(std)
	for next < len(stages) && res.err == nil {
		if ctx.Err() != nil {
			return interrupted(ctx)
		}
		input := stageInput{table: res.table, piped: next > 0 && res.table == nil}
		segment := stdio{in: std.in, out: std.out, err: std.err}
		if next > 0 {
			segment.in = bytes.NewReader(text)
		}
		plan := s.planSegment(ctx, stages[next:], input, std.err)
		if streamsRows && plan.processes > 0 && !plan.isLast && !plan.takeLines {
			if stream, ok := s.planRowStream(ctx, stages[next+plan.length:], std); ok {
				var streamed bool
				res, text, streamed = s.runRowStream(ctx, stages[next:next+plan.length], stream, segment)
				if streamed {
					break
				}
				next += plan.length
				continue
			}
		}
		var held captureBuffer
		if !plan.isLast {
			segment.out = &held
		}
		res = s.runSegment(ctx, stages[next:next+plan.length], plan, input, segment)
		text = held.finish(ctx)
		next += plan.length
	}
	if res.err != nil {
		return outcome{code: res.code, err: res.err}
	}
	return res
}

func (s *Session) runFusedPrefix(ctx context.Context, stages []*stage) (outcome, int) {
	commands := make([]*syntax.Command, len(stages))
	for i, st := range stages {
		commands[i] = st.cmd
	}
	plan, consumed, ok := s.planFusedPrefix(commands)
	if !ok {
		return outcome{}, 0
	}
	tbl, ok := plan.run(ctx)
	if !ok {
		return outcome{}, 0
	}
	return outcome{table: tbl}, consumed
}

type segmentPlan struct {
	length    int
	processes int
	takeLines bool
	sortTake  bool
	lineLimit int
	isLast    bool
}

func (s *Session) planSegment(ctx context.Context, stages []*stage, input stageInput, stderr io.Writer) segmentPlan {
	plan := segmentPlan{length: 1}
	if input.table != nil {
		if limit, ok := s.leadingSortTake(ctx, stages, stderr); ok {
			plan.length = 2
			plan.sortTake, plan.lineLimit = true, limit
		}
	} else {
		plan.processes = s.leadingProcesses(ctx, stages, stderr)
	}
	if plan.processes > 0 {
		plan.length = plan.processes
		if length, limit, ok := s.leadingTake(ctx, stages[plan.processes:], stderr); ok {
			plan.length += length
			plan.takeLines, plan.lineLimit = true, limit
		}
	}
	plan.isLast = plan.length == len(stages)
	return plan
}

func (s *Session) leadingSortTake(ctx context.Context, stages []*stage, stderr io.Writer) (limit int, ok bool) {
	if len(stages) < 2 {
		return 0, false
	}
	stSort, stTake := stages[0], stages[1]
	if !hasOnlyArgs(stSort.cmd) || !hasOnlyArgs(stTake.cmd) {
		return 0, false
	}
	if stSort.cmd.Args[0].Raw != "sort" || stTake.cmd.Args[0].Raw != "take" || len(stTake.cmd.Args) != 2 {
		return 0, false
	}
	s.mu.Lock()
	_, sortFn := s.funcs["sort"]
	_, takeFn := s.funcs["take"]
	s.mu.Unlock()
	if sortFn || takeFn {
		return 0, false
	}
	if stSort.expand(ctx, s, stderr) != nil || len(stSort.words) < 2 || stSort.words[0] != "sort" {
		return 0, false
	}
	if stTake.expand(ctx, s, stderr) != nil || len(stTake.words) != 2 || stTake.words[0] != "take" {
		return 0, false
	}
	limit, err := strconv.Atoi(stTake.words[1])
	return limit, err == nil && limit >= 0
}

func (s *Session) leadingProcesses(ctx context.Context, stages []*stage, stderr io.Writer) int {
	for i, st := range stages {
		if !s.runsAsProcess(ctx, st, stderr) && (i == 0 || !s.runsAsLineFilter(ctx, st, stderr)) {
			return i
		}
	}
	return len(stages)
}

func (s *Session) runsAsProcess(ctx context.Context, st *stage, stderr io.Writer) bool {
	if !canRunProcessGroups || s.isReadOnly() || !st.hasPlainWords() {
		return false
	}
	name := st.cmd.Args[0].Raw
	if _, isTable, err := s.namedTable(st.cmd); isTable || err != nil || (s.runsInShell(name) && !s.isBuiltinGrep(name)) {
		return false
	}
	if st.expand(ctx, s, stderr) != nil || len(st.words) == 0 {
		return false
	}
	if s.runsInShell(st.words[0]) && !s.needsInstalledGrep(st.words) {
		return false
	}
	path, err := s.lookPath(st.words[0])
	if err == nil {
		st.resolvedPath = path
	}
	return err == nil
}

func (st *stage) hasPlainWords() bool {
	if st.cmd.Remote != nil || len(st.cmd.Args) == 0 || st.cmd.HasRawArgs() {
		return false
	}
	for _, w := range st.cmd.Args {
		if w.HasProcessSubstitution() {
			return false
		}
	}
	for _, redirect := range st.cmd.Redirects {
		if redirect.Target.HasProcessSubstitution() {
			return false
		}
	}
	return true
}

func (s *Session) runsInShell(name string) bool {
	s.mu.Lock()
	_, isFunction := s.funcs[name]
	s.mu.Unlock()
	return isFunction || s.isBuiltin(name)
}

func (s *Session) leadingTake(ctx context.Context, stages []*stage, stderr io.Writer) (length, limit int, ok bool) {
	if len(stages) > 1 && commandText(stages[0].cmd) == "lines" && len(stages[0].cmd.Redirects) == 0 {
		length++
	}
	if length == len(stages) {
		return 0, 0, false
	}
	take := stages[length]
	if len(take.cmd.Args) != 2 || take.cmd.Args[0].Raw != "take" || len(take.cmd.Redirects) > 0 {
		return 0, 0, false
	}
	if take.expand(ctx, s, stderr) != nil || len(take.words) != 2 {
		return 0, 0, false
	}
	limit, err := strconv.Atoi(take.words[1])
	return length + 1, limit, err == nil && limit >= 0
}

func (s *Session) runSegment(ctx context.Context, stages []*stage, plan segmentPlan, input stageInput, std stdio) outcome {
	if plan.sortTake {
		defer stages[0].procSub.removeAll()
		defer stages[1].procSub.removeAll()
		tbl, err := opSortLimit(input.table, stages[0].words[1:], plan.lineLimit)
		return outcome{table: tbl, code: errCode(err), err: err}
	}
	if len(stages) == 1 {
		return s.execCommand(ctx, stages[0], input, std)
	}
	commands, code, err := s.resolveProcesses(ctx, stages[:plan.processes])
	if err != nil {
		return outcome{code: code, err: err}
	}
	if plan.takeLines {
		tbl, err := s.readFirstLines(ctx, commands, std, plan.lineLimit)
		if ctx.Err() != nil {
			return interrupted(ctx)
		}
		return outcome{table: tbl, code: errCode(err), err: err}
	}
	code, err = s.runProcesses(ctx, commands, std, plan.isLast)
	return outcome{code: code, printed: err == nil, err: err}
}

func (s *Session) resolveProcesses(ctx context.Context, stages []*stage) (commands []externalCommand, code int, err error) {
	for i, st := range stages {
		if i > 0 && st.resolvedPath == "" {
			filter, err := newLineFilter(st)
			if err != nil {
				return nil, exitGrepFailure, err
			}
			upstream := &commands[len(commands)-1]
			upstream.filters = append(upstream.filters, filter)
			upstream.text += " | " + commandText(st.cmd)
			continue
		}
		command, err := s.resolveExternal(ctx, st)
		if err != nil {
			return nil, errCode(err), err
		}
		command.redirects = st.cmd.Redirects
		commands = append(commands, command)
	}
	return commands, 0, nil
}
