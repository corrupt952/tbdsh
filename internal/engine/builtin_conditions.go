package engine

import (
	"context"
	"fmt"
)

type conditionEvaluator func(args []string, resolvePath func(string) string) (bool, error)

var conditionBuiltins = []builtinSpec{
	{
		name:     "test",
		category: categoryShell,
		summary:  "evaluate a condition",
		readOnly: readOnlyAllowed,
		flags:    takesRawArguments,
		run:      evaluates(evalTestCommand),
	},
	{
		name:     "[",
		category: categoryShell,
		summary:  "evaluate a condition up to ]",
		readOnly: readOnlyAllowed,
		flags:    takesRawArguments,
		run:      evaluates(evalSingleBracket),
	},
	{
		name:     "[[",
		category: categoryShell,
		summary:  "evaluate a condition with patterns up to ]]",
		readOnly: readOnlyAllowed,
		flags:    takesRawArguments,
		run:      evaluates(evalDoubleBracket),
	},
	{
		name:     "true",
		category: categoryShell,
		summary:  "succeed",
		readOnly: readOnlyAllowed,
		flags:    takesRawArguments,
		run:      alwaysExits(0),
	},
	{
		name:     "false",
		category: categoryShell,
		summary:  "fail",
		readOnly: readOnlyAllowed,
		flags:    takesRawArguments,
		run:      alwaysExits(1),
	},
}

func evaluates(evaluate conditionEvaluator) builtinFunc {
	return func(_ context.Context, s *Session, call builtinCall) builtinResult {
		holds, err := evaluate(call.args, s.resolvePath)
		switch {
		case err != nil:
			fmt.Fprintf(call.stderr, "%s: %v\n", call.name, err)
			return exitStatus(2)
		case holds:
			return exitStatus(0)
		default:
			return exitStatus(1)
		}
	}
}

func alwaysExits(code int) builtinFunc {
	return func(context.Context, *Session, builtinCall) builtinResult {
		return exitStatus(code)
	}
}
