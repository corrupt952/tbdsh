package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

var interactiveBuiltins = []builtinSpec{
	{
		name:     "last",
		category: categoryShell,
		summary:  "return the previous result table",
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run:      runLast,
	},
	{
		name:        "results",
		category:    categoryShell,
		summary:     "list the kept results ($_N), or clear them",
		readOnly:    readOnlyAllowed,
		operands:    atMost(1),
		completions: hintedValues{{"clear", "forget every kept result"}},
		columns:     resultsSchema.columns(),
		run:         runResults,
	},
	{
		name:     "keep",
		category: categorySource,
		summary:  "show piped output as it arrives and keep it as $_",
		input:    pipeText,
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run:      runKeep,
	},
	{
		name:     "echo",
		aliases:  []string{"print"},
		category: categoryShell,
		summary:  "print arguments",
		flags:    takesRawArguments,
		readOnly: readOnlyAllowed,
		run:      runEcho,
	},
	{
		name:     "history",
		category: categoryShell,
		summary:  "list entered commands",
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run:      runHistory,
	},
	{
		name:     "repl-mode",
		category: categoryShell,
		summary:  "show or set the key bindings",
		readOnly: readOnlyAllowed,
		operands: atMost(1),
		completions: hintedValues{
			{"emacs", "emacs keybindings"},
			{"vi", "vi modal keybindings"},
		},
		run: runReplMode,
	},
	{
		name:     "hook",
		category: categoryShell,
		summary:  "manage lifecycle hooks",
		flags:    parsesFlags,
		readOnly: hookReadOnlyRule,
		completions: hintedValues{
			{"add", "register lifecycle hook"},
			{"list", "list registered hooks"},
			{"remove", "remove lifecycle hook"},
		},
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinHook(call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "complete",
		category: categoryShell,
		summary:  "manage completion rules",
		flags:    parsesFlags,
		readOnly: completeReadOnlyRule,
		completions: hintedValues{
			{"--cobra", "register Cobra __complete CLI"},
			{"--clap", "register Clap dynamic CLI"},
			{"-l", "list custom/dynamic completions"},
			{"-r", "remove completion rule"},
		},
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinComplete(call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "help",
		category: categoryShell,
		summary:  "list builtins",
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinHelp(call.args, call.stdout))
		},
	},
}

func runLast(_ context.Context, s *Session, _ builtinCall) builtinResult {
	tbl := s.LastTable()
	if tbl == nil {
		return failed(errors.New("last: no previous table"))
	}
	return tableOrError(tbl, nil)
}

func runEcho(_ context.Context, _ *Session, call builtinCall) builtinResult {
	end := "\n"
	if len(call.args) > 0 && call.args[0] == "-n" {
		end = ""
		call.args = call.args[1:]
	}
	_, _ = io.WriteString(call.stdout, call.argText()+end)
	return exitStatus(0)
}

func runHistory(_ context.Context, s *Session, call builtinCall) builtinResult {
	for i, entry := range s.History() {
		fmt.Fprintf(call.stdout, "%5d  %s\n", i+1, entry.Command)
	}
	return exitStatus(0)
}

func runReplMode(_ context.Context, s *Session, call builtinCall) builtinResult {
	if len(call.args) == 0 {
		mode := s.GetEnv("TBDSH_EDIT_MODE")
		if mode == "" {
			mode = "emacs"
		}
		fmt.Fprintln(call.stdout, mode)
		return exitStatus(0)
	}
	mode := strings.ToLower(strings.TrimSpace(call.args[0]))
	if mode != "vi" && mode != "emacs" {
		return failed(fmt.Errorf("repl-mode: expected 'vi' or 'emacs', got %q", call.args[0]))
	}
	s.SetEnv("TBDSH_EDIT_MODE", mode)
	return exitStatus(0)
}

func (s *Session) builtinHelp(_ []string, stdout io.Writer) int {
	const lineFormat = "  %-16s %s\n"
	fmt.Fprintln(stdout, "tbdsh - next-generation columnar relational shell")
	for _, group := range builtinCategories {
		fmt.Fprintf(stdout, "\n%s:\n", group.title)
		for _, spec := range builtins.inCategory(group.category) {
			fmt.Fprintf(stdout, lineFormat, strings.Join(spec.names(), ", "), spec.summary)
		}
	}
	fmt.Fprintf(stdout, lineFormat, "@node <pipeline>", "run a pipeline on a registered node")
	return 0
}
