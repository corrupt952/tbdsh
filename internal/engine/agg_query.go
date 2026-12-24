package engine

import (
	"fmt"
	"strings"
)

type aggSpec struct {
	alias string
	fn    string
	col   string
}

func (sp aggSpec) countsRows() bool {
	return sp.fn == "count" && (sp.col == "" || sp.col == "*")
}

type aggQuery struct {
	specs   []aggSpec
	groupBy []string
}

func parseAggQuery(raw string) (aggQuery, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return aggQuery{}, fmt.Errorf("agg: missing aggregate expressions")
	}

	metricPart, groupPart := raw, ""
	if idx := findTopLevelKeyword(raw, "by"); idx >= 0 {
		metricPart = strings.TrimSpace(raw[:idx])
		groupPart = strings.TrimSpace(raw[idx+len("by"):])
	}

	var query aggQuery
	for _, term := range splitAggTerms(metricPart) {
		spec, err := parseAggTerm(term)
		if err != nil {
			return aggQuery{}, err
		}
		query.specs = append(query.specs, spec)
	}
	if len(query.specs) == 0 {
		return aggQuery{}, fmt.Errorf("agg: no aggregate expressions")
	}
	for _, word := range strings.Fields(groupPart) {
		query.groupBy = append(query.groupBy, splitCommaWords(word)...)
	}
	return query, nil
}

func splitAggTerms(s string) []string {
	var terms []string
	depth, start := 0, 0
	flush := func(end int) {
		if term := strings.TrimSpace(s[start:end]); term != "" {
			terms = append(terms, term)
		}
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',', ' ', '\t':
			if depth == 0 {
				flush(i)
				start = i + 1
			}
		}
	}
	flush(len(s))
	return terms
}

func parseAggTerm(term string) (aggSpec, error) {
	alias, call := "", term
	if eq := strings.IndexByte(term, '='); eq > 0 {
		alias = strings.TrimSpace(term[:eq])
		call = strings.TrimSpace(term[eq+1:])
	}
	open := strings.IndexByte(call, '(')
	if open <= 0 || strings.LastIndexByte(call, ')') != len(call)-1 {
		return aggSpec{}, fmt.Errorf("agg: invalid aggregate term %q", term)
	}
	spec := aggSpec{
		alias: alias,
		fn:    strings.ToLower(strings.TrimSpace(call[:open])),
		col:   strings.TrimSpace(call[open+1 : len(call)-1]),
	}
	switch spec.fn {
	case "count", "sum", "avg", "min", "max", "p95":
	default:
		return aggSpec{}, fmt.Errorf("agg: unsupported function %q", spec.fn)
	}
	if spec.fn != "count" && spec.col == "" {
		return aggSpec{}, fmt.Errorf("agg: %s() requires a column name", spec.fn)
	}
	if spec.alias == "" {
		spec.alias = spec.fn
		if !spec.countsRows() {
			spec.alias += "_" + spec.col
		}
	}
	return spec, nil
}

func findTopLevelKeyword(s, kw string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '(':
			depth++
		case s[i] == ')':
			if depth > 0 {
				depth--
			}
		case depth == 0 && i+len(kw) <= len(s) && strings.EqualFold(s[i:i+len(kw)], kw):
			startsWord := i == 0 || s[i-1] == ' ' || s[i-1] == '\t' || s[i-1] == ','
			end := i + len(kw)
			endsWord := end == len(s) || s[end] == ' ' || s[end] == '\t'
			if startsWord && endsWord {
				return i
			}
		}
	}
	return -1
}
