package engine

import (
	"context"
	"io"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

const exitGrepFailure = 2

type lineFilter struct {
	query     grepQuery
	matches   func(string) bool
	redirects []syntax.Redirect
}

func newLineFilter(st *stage) (lineFilter, error) {
	query, err := parseGrepArgs(st.words[1:])
	if err != nil {
		return lineFilter{}, err
	}
	matches, err := query.matcher()
	return lineFilter{query: query, matches: matches, redirects: st.cmd.Redirects}, err
}

func (f lineFilter) run(in io.Reader, out io.Writer) (res builtinResult, readAll bool) {
	return f.query.copyMatchingLines(in, out, f.matches)
}

func (s *Session) runsAsLineFilter(ctx context.Context, st *stage, stderr io.Writer) bool {
	if !st.hasPlainWords() || !s.isBuiltinGrep(st.cmd.Args[0].Raw) || st.expand(ctx, s, stderr) != nil {
		return false
	}
	query, err := parseGrepArgs(st.words[1:])
	return err != nil || (query.externalFlag == "" && len(query.paths) == 0 && !query.recursive)
}

func (s *Session) isBuiltinGrep(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, isFunction := s.funcs[name]
	return name == "grep" && !isFunction
}

func (s *Session) needsInstalledGrep(words []string) bool {
	if !s.isBuiltinGrep(words[0]) {
		return false
	}
	query, err := parseGrepArgs(words[1:])
	return err == nil && query.externalFlag != ""
}
