package engine

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type abbreviation struct {
	name      string
	expansion string
}

var abbrSchema = rowSchema[abbreviation]{
	strColumn("name", func(a abbreviation) string { return a.name }),
	strColumn("expansion", func(a abbreviation) string { return a.expansion }),
}

func (s *Session) LookupAbbr(word string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	expansion, ok := s.abbrs[word]
	return expansion, ok
}

func (s *Session) SetAbbr(name, expansion string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownAbbrs()
	if s.abbrs == nil {
		s.abbrs = make(map[string]string)
	}
	s.abbrs[name] = expansion
}

func (s *Session) RemoveAbbr(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownAbbrs()
	_, ok := s.abbrs[name]
	delete(s.abbrs, name)
	return ok
}

func (s *Session) abbrTable() *table.Table {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := make([]abbreviation, 0, len(s.abbrs))
	for name, expansion := range s.abbrs {
		rows = append(rows, abbreviation{name: name, expansion: expansion})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
	return abbrSchema.build(rows)
}

func (s *Session) changeAbbrs(action string, operands []string) error {
	switch {
	case action == "add" && len(operands) < 2:
		return errors.New("abbr: usage: abbr add <name> <expansion...>")
	case action == "add" && operands[0] == "":
		return errors.New("abbr: the name must not be empty")
	case action == "add":
		s.SetAbbr(operands[0], strings.Join(operands[1:], " "))
		return nil
	case len(operands) < 1:
		return errors.New("abbr: usage: abbr remove <name>")
	default:
		for _, name := range operands {
			s.RemoveAbbr(name)
		}
		return nil
	}
}

func (s *Session) builtinAbbr(args []string) (*table.Table, error) {
	lists := false
	flags := newFlagSet("abbr")
	flags.stopAtOperand = true
	flags.toggle(&lists, "-l", "--list")
	args, err := flags.parse(args)
	if err != nil {
		return nil, err
	}
	if lists && len(args) > 0 {
		return nil, tooManyArguments("abbr -l")
	}
	if lists || len(args) == 0 {
		return s.abbrTable(), nil
	}
	switch args[0] {
	case "list", "add", "remove", "rm", "del", "delete":
		operands, err := withoutLeadingFlags("abbr "+args[0], args[1:])
		switch {
		case err != nil:
			return nil, err
		case args[0] != "list":
			return nil, s.changeAbbrs(args[0], operands)
		case len(operands) > 0:
			return nil, tooManyArguments("abbr list")
		}
		return s.abbrTable(), nil
	}
	if len(args) >= 2 {
		s.SetAbbr(args[0], strings.Join(args[1:], " "))
		return nil, nil
	}
	if name, expansion, hasValue := splitAssignment(args[0]); hasValue {
		s.SetAbbr(strings.TrimSpace(name), strings.TrimSpace(expansion))
		return nil, nil
	}
	expansion, ok := s.LookupAbbr(args[0])
	if !ok {
		return nil, fmt.Errorf("abbr: unknown abbreviation %q", args[0])
	}
	return abbrSchema.build([]abbreviation{{name: args[0], expansion: expansion}}), nil
}
