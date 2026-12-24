package engine

import (
	"context"
	"fmt"
	"io"
	"sort"
)

var commandNameBuiltins = []builtinSpec{
	{
		name:      "which",
		aliases:   []string{"type"},
		category:  categoryShell,
		summary:   "show what a command name refers to",
		installed: whenUnsupported(nil),
		readOnly:  readOnlyAllowed,
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinWhich(call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "command",
		category: categoryShell,
		summary:  "run an installed command, bypassing builtins and aliases",
		flags:    parsesFlags,
		readOnly: commandReadOnlyRule,
		run:      runCommand,
	},
	{
		name:     "alias",
		category: categoryShell,
		summary:  "list or define aliases",
		readOnly: readOnlyAllowed,
		run:      runAlias,
	},
	{
		name:     "unalias",
		category: categoryShell,
		summary:  "remove aliases",
		flags:    acceptsFlags("-a"),
		readOnly: readOnlyAllowed,
		run:      runUnalias,
	},
	{
		name:     "abbr",
		category: categoryShell,
		summary:  "manage inline abbreviations",
		flags:    parsesFlags,
		readOnly: readOnlyAllowed,
		columns:  abbrSchema.columns(),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrError(s.builtinAbbr(call.args))
		},
	},
}

type nameKind uint8

const (
	nameNotFound nameKind = iota
	nameBuiltin
	nameFunction
	nameAlias
	nameFile
)

func (s *Session) resolveCommandName(name string) (kind nameKind, target string) {
	s.mu.Lock()
	_, isFunction := s.funcs[name]
	expansion, isAlias := s.aliases[name]
	s.mu.Unlock()
	if isAlias {
		return nameAlias, expansion
	}
	if isFunction {
		return nameFunction, ""
	}
	if s.isBuiltin(name) {
		return nameBuiltin, ""
	}
	if path, err := s.lookPath(name); err == nil {
		return nameFile, path
	}
	return nameNotFound, ""
}

func (s *Session) builtinWhich(args []string, stdout, stderr io.Writer) int {
	code := 0
	if len(args) == 0 {
		code = 1
	}
	for _, name := range args {
		switch kind, target := s.resolveCommandName(name); kind {
		case nameBuiltin:
			fmt.Fprintf(stdout, "%s: tbdsh builtin\n", name)
		case nameFunction:
			fmt.Fprintf(stdout, "%s: function\n", name)
		case nameAlias:
			fmt.Fprintf(stdout, "%s: alias (%s)\n", name, target)
		case nameFile:
			fmt.Fprintln(stdout, target)
		default:
			fmt.Fprintf(stderr, "%s: not found\n", name)
			code = 1
		}
	}
	return code
}

type commandLookup uint8

const (
	runsCommand commandLookup = iota
	printsName
	describesName
)

func parseCommandArgs(args []string) (lookup commandLookup, words []string, err error) {
	flags := newFlagSet("command")
	flags.stopAtOperand = true
	flags.call(func() { lookup = printsName }, "-v")
	flags.call(func() { lookup = describesName }, "-V")
	words, err = flags.parse(args)
	return lookup, words, err
}

func commandReadOnlyRule(name string, args []string) string {
	lookup, words, err := parseCommandArgs(args)
	if err != nil || lookup != runsCommand || len(words) == 0 {
		return ""
	}
	return name + " " + words[0]
}

func runCommand(ctx context.Context, s *Session, call builtinCall) builtinResult {
	lookup, words, err := parseCommandArgs(call.args)
	switch {
	case err != nil:
		return exitStatus(reportFailure(call.stderr, err))
	case len(words) == 0 && lookup != runsCommand:
		return exitStatus(1)
	case len(words) == 0:
		return exitStatus(0)
	case lookup == printsName:
		return exitStatus(s.printCommandNames(words, call.stdout))
	case lookup == describesName:
		return exitStatus(s.describeCommandNames(words, call.stdout, call.stderr))
	default:
		return runInstalledCommand(ctx, s, words[0], words[1:], call)
	}
}

func (s *Session) printCommandNames(names []string, stdout io.Writer) int {
	code := 0
	for _, name := range names {
		switch kind, target := s.resolveCommandName(name); kind {
		case nameBuiltin, nameFunction:
			fmt.Fprintln(stdout, name)
		case nameAlias:
			fmt.Fprintf(stdout, "alias %s='%s'\n", name, target)
		case nameFile:
			fmt.Fprintln(stdout, target)
		default:
			code = 1
		}
	}
	return code
}

func (s *Session) describeCommandNames(names []string, stdout, stderr io.Writer) int {
	code := 0
	for _, name := range names {
		switch kind, target := s.resolveCommandName(name); kind {
		case nameBuiltin:
			fmt.Fprintf(stdout, "%s is a tbdsh builtin\n", name)
		case nameFunction:
			fmt.Fprintf(stdout, "%s is a function\n", name)
		case nameAlias:
			fmt.Fprintf(stdout, "%s is an alias for %s\n", name, target)
		case nameFile:
			fmt.Fprintf(stdout, "%s is %s\n", name, target)
		default:
			fmt.Fprintf(stderr, "command: %s: not found\n", name)
			code = 1
		}
	}
	return code
}

func runAlias(_ context.Context, s *Session, call builtinCall) builtinResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	args := call.args
	if len(args) == 0 {
		for name := range s.aliases {
			args = append(args, name)
		}
		sort.Strings(args)
	}
	code := 0
	for _, arg := range args {
		name, expansion, defines := splitAssignment(arg)
		if defines {
			s.ownAliases()
			s.aliases[name] = expansion
			continue
		}
		expansion, ok := s.aliases[name]
		if !ok {
			code = 1
			continue
		}
		fmt.Fprintf(call.stdout, "%s='%s'\n", name, expansion)
	}
	return exitStatus(code)
}

func runUnalias(_ context.Context, s *Session, call builtinCall) builtinResult {
	if len(call.args) == 0 {
		fmt.Fprintln(call.stderr, "unalias: usage: unalias [-a] name [name ...]")
		return exitStatus(2)
	}
	code := 0
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownAliases()
	for _, name := range call.args {
		if name == "-a" {
			for existing := range s.aliases {
				delete(s.aliases, existing)
			}
			continue
		}
		if _, ok := s.aliases[name]; !ok {
			fmt.Fprintf(call.stderr, "unalias: %s: not found\n", name)
			code = 1
			continue
		}
		delete(s.aliases, name)
	}
	return exitStatus(code)
}
