package engine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type quoteScanner struct {
	quote   byte
	escaped bool
	parens  int
}

func (q *quoteScanner) topLevel(ch byte) bool {
	switch {
	case q.escaped:
		q.escaped = false
		return false
	case q.quote == '"' && ch == '\\':
		q.escaped = true
		return false
	case q.quote != 0:
		if ch == q.quote {
			q.quote = 0
		}
		return false
	case ch == '\'' || ch == '"':
		q.quote = ch
		return false
	case ch == '(':
		q.parens++
	case ch == ')' && q.parens > 0:
		q.parens--
	}
	return q.parens == 0
}

func splitTopLevelCommas(s string) []string {
	var parts []string
	add := func(part string) {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	var scan quoteScanner
	start := 0
	for i := 0; i < len(s); i++ {
		if scan.topLevel(s[i]) && s[i] == ',' {
			add(s[start:i])
			start = i + 1
		}
	}
	add(s[start:])
	return parts
}

func findAssignEq(s string) int {
	var scan quoteScanner
	for i := 0; i < len(s); i++ {
		if !scan.topLevel(s[i]) || s[i] != '=' {
			continue
		}
		if i+1 < len(s) && s[i+1] == '=' {
			i++
			continue
		}
		if i > 0 && strings.IndexByte("!<>~", s[i-1]) >= 0 {
			continue
		}
		return i
	}
	return -1
}

func (s *Session) opUpdate(tbl *table.Table, argStr string) (*table.Table, error) {
	if tbl == nil {
		return nil, errors.New("update: no input table")
	}
	assigns := splitTopLevelCommas(argStr)
	if len(assigns) == 0 {
		return nil, errors.New("update: usage: update <col> = <expr> [, <col2> = <expr2> ...]")
	}
	out := cloneTable(tbl)
	for _, assign := range assigns {
		if err := s.updateColumn(out, assign); err != nil {
			return nil, fmt.Errorf("update: %w", err)
		}
	}
	return out, nil
}

func (s *Session) updateColumn(out *table.Table, assign string) error {
	eq := findAssignEq(assign)
	if eq < 0 {
		return fmt.Errorf("expected <col> = <expr>, got %q", assign)
	}
	name, source := strings.TrimSpace(assign[:eq]), strings.TrimSpace(assign[eq+1:])
	if name == "" || source == "" {
		return fmt.Errorf("expected <col> = <expr>, got %q", assign)
	}
	replaced := columnNamed(out, name)
	col, err := s.evalColumn(out, name, source, replaced, true)
	if err != nil {
		return fmt.Errorf("column %q: %w", name, err)
	}
	setColumn(out, col)
	return nil
}
