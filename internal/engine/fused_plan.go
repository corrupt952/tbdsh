package engine

import (
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

type fusedPlan struct {
	path      string
	format    fusedFormat
	where     syntax.Expr
	whereCols []string
	agg       *aggQuery
	limits    streamLimits
}

func newFusedPlan(path string, where syntax.Expr, agg *aggQuery) (*fusedPlan, bool) {
	if where == nil && agg == nil {
		return nil, false
	}
	format, ok := fusedFormatOf(path)
	if !ok {
		return nil, false
	}
	plan := &fusedPlan{path: path, format: format, where: where, agg: agg, limits: defaultStreamLimits}
	if where != nil {
		plan.whereCols, ok = fusedPredicateColumns(where)
		if !ok {
			return nil, false
		}
	}
	if agg != nil {
		for _, spec := range agg.specs {
			if spec.fn == "p95" {
				return nil, false
			}
		}
	}
	return plan, true
}

func (p *fusedPlan) aggColumns() []string {
	names := append([]string(nil), p.whereCols...)
	for _, spec := range p.agg.specs {
		if !spec.countsRows() {
			names = append(names, spec.col)
		}
	}
	return append(names, p.agg.groupBy...)
}

func (s *Session) planFusedPrefix(commands []*syntax.Command) (plan *fusedPlan, consumed int, ok bool) {
	path, ok := literalOpenPath(commands[0])
	if !ok {
		return nil, 0, false
	}
	consumed = 1
	var where syntax.Expr
	if args, ok := fusedStageArgs(commands[consumed:], "where"); ok {
		expr, err := syntax.ParseExpr(args)
		if err != nil {
			return nil, 0, false
		}
		where = expr
		consumed++
	}
	var agg *aggQuery
	if args, ok := fusedStageArgs(commands[consumed:], "agg"); ok {
		query, err := parseAggQuery(args)
		if err != nil {
			return nil, 0, false
		}
		agg = &query
		consumed++
	}
	plan, ok = newFusedPlan(s.resolvePath(path), where, agg)
	return plan, consumed, ok
}

func literalOpenPath(cmd *syntax.Command) (string, bool) {
	if !hasOnlyArgs(cmd) || len(cmd.Args) != 2 || cmd.Args[1].HasBraces {
		return "", false
	}
	if name := cmd.Args[0].Raw; name != "open" && name != "read" {
		return "", false
	}
	var path strings.Builder
	for _, part := range cmd.Args[1].Parts {
		if part.Kind != syntax.PartLiteral || (!part.Quoted && strings.ContainsAny(part.Text, globCharacters)) {
			return "", false
		}
		path.WriteString(part.Text)
	}
	return path.String(), path.Len() > 0 && !looksLikeFlag(path.String())
}

func fusedStageArgs(commands []*syntax.Command, name string) (string, bool) {
	if len(commands) == 0 || !hasOnlyArgs(commands[0]) || commands[0].Args[0].Raw != name {
		return "", false
	}
	return commands[0].RawArgs, true
}

func hasOnlyArgs(cmd *syntax.Command) bool {
	return cmd.Remote == nil && len(cmd.Args) > 0 && len(cmd.Env) == 0 && len(cmd.Redirects) == 0
}
