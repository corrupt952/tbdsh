package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var environmentBuiltins = []builtinSpec{
	{
		name:     "export",
		category: categoryShell,
		summary:  "set environment variables",
		readOnly: readOnlyAllowed,
		run:      runExport,
	},
	{
		name:     "unset",
		category: categoryShell,
		summary:  "remove variables",
		readOnly: readOnlyAllowed,
		run:      runUnset,
	},
	{
		name:     "env",
		category: categoryShell,
		summary:  "print environment variables, or run a command with changes",
		flags:    takesRawArguments,
		readOnly: func(name string, args []string) string {
			if len(args) == 0 {
				return ""
			}
			return "external " + name
		},
		run: runEnv,
	},
	{
		name:     "env-apply",
		category: categoryShell,
		summary:  "apply a set of environment changes",
		flags:    parsesFlags,
		readOnly: readOnlyAllowed,
		columns:  envChangeSchema.columns(),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrError(s.builtinEnvApply(call.args, call.stdin))
		},
	},
	{
		name:     "env-rollback",
		category: categoryShell,
		summary:  "undo the last env-apply",
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		columns:  envChangeSchema.columns(),
		run: func(_ context.Context, s *Session, _ builtinCall) builtinResult {
			return tableOrError(s.builtinEnvRollback())
		},
	},
	{
		name:     "local",
		category: categoryShell,
		summary:  "declare function-local variables",
		readOnly: readOnlyAllowed,
		run:      runLocal,
	},
	{
		name:     "shift",
		category: categoryShell,
		summary:  "drop leading positional parameters",
		readOnly: readOnlyAllowed,
		operands: atMost(1),
		run:      runShift,
	},
}

func splitAssignment(arg string) (name, value string, hasValue bool) {
	if eq := strings.IndexByte(arg, '='); eq > 0 {
		return arg[:eq], arg[eq+1:], true
	}
	return arg, "", false
}

func runExport(_ context.Context, s *Session, call builtinCall) builtinResult {
	for _, arg := range call.args {
		if name, value, hasValue := splitAssignment(arg); hasValue {
			s.SetEnv(name, value)
		}
	}
	return exitStatus(0)
}

func runUnset(_ context.Context, s *Session, call builtinCall) builtinResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownEnv()
	s.ownVars()
	s.ownTableVars()
	for _, name := range call.args {
		delete(s.env, name)
		delete(s.vars, name)
		delete(s.tableVars, name)
	}
	return exitStatus(0)
}

func runEnv(ctx context.Context, s *Session, call builtinCall) builtinResult {
	if len(call.args) > 0 {
		return runInstalledCommand(ctx, s, "env", call.args, call)
	}
	env := s.Env()
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(call.stdout, "%s=%s\n", name, env[name])
	}
	return exitStatus(0)
}

func runLocal(_ context.Context, s *Session, call builtinCall) builtinResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.localFrames) == 0 {
		return failed(errors.New("local: can only be used in a function"))
	}
	s.ownVars()
	last := len(s.localFrames) - 1
	frame := s.localFrames[last]
	if frame == nil {
		frame = make(map[string]localSave, len(call.args))
		s.localFrames[last] = frame
	}
	for _, arg := range call.args {
		name, value, hasValue := splitAssignment(arg)
		if _, isSecret := s.secrets[name]; isSecret {
			continue
		}
		old, existed := s.vars[name]
		if _, saved := frame[name]; !saved {
			frame[name] = localSave{val: old, existed: existed}
		}
		if hasValue || !existed {
			s.vars[name] = value
		}
	}
	return exitStatus(0)
}

func runShift(_ context.Context, s *Session, call builtinCall) builtinResult {
	count := 1
	if len(call.args) > 0 {
		n, err := strconv.Atoi(call.args[0])
		if err != nil || n < 0 {
			fmt.Fprintf(call.stderr, "shift: invalid shift count %q\n", call.args[0])
			return exitStatus(1)
		}
		count = n
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if count > len(s.posArgs) {
		fmt.Fprintf(call.stderr, "shift: shift count (%d) exceeds positional parameters (%d)\n", count, len(s.posArgs))
		return exitStatus(1)
	}
	s.posArgs = s.posArgs[count:]
	return exitStatus(0)
}
