package engine

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type hookKind int

const (
	chpwdHook hookKind = iota
	precmdHook
	preexecHook
	onExitHook
	hookKindCount
)

var hookNames = [hookKindCount]string{"chpwd", "precmd", "preexec", "on-exit"}

type hookList struct {
	commands []string
	running  bool
}

type sessionHooks [hookKindCount]hookList

func hookKindNames() string {
	return strings.Join(hookNames[:], "|")
}

func findHookKind(name string) (hookKind, error) {
	for kind, known := range hookNames {
		if known == strings.ToLower(name) {
			return hookKind(kind), nil
		}
	}
	return 0, fmt.Errorf("hook: unknown hook kind %q (use %s)", name, hookKindNames())
}

func hookReadOnlyRule(name string, args []string) string {
	if len(args) == 0 || args[0] == "list" {
		return ""
	}
	return name + " " + args[0]
}

func (s *Session) builtinHook(args []string, stdout, stderr io.Writer) int {
	action, operands, err := splitSubcommand("hook", args)
	if err != nil {
		return reportFailure(stderr, err)
	}
	switch action {
	case "", "list":
		if len(operands) > 0 {
			err = tooManyArguments("hook list")
			break
		}
		s.listHooks(stdout)
	case "add":
		err = s.addHook(operands)
	case "rm", "remove":
		err = s.removeHook(operands)
	case "clear":
		err = s.clearHooks(operands)
	default:
		err = fmt.Errorf("hook: unknown subcommand %q (use add|rm|list|clear)", action)
	}
	return reportFailure(stderr, err)
}

func (s *Session) listHooks(stdout io.Writer) {
	s.mu.Lock()
	var lines []string
	for kind := range s.hooks {
		for _, command := range s.hooks[kind].commands {
			lines = append(lines, hookNames[kind]+"\t"+command)
		}
	}
	s.mu.Unlock()
	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
}

func (s *Session) addHook(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("hook: usage: hook add %s <cmd>", hookKindNames())
	}
	kind, err := findHookKind(args[0])
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	hook := &s.hooks[kind]
	hook.commands = append(hook.commands, strings.Join(args[1:], " "))
	return nil
}

func (s *Session) removeHook(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("hook: usage: hook rm %s <cmd|index>", hookKindNames())
	}
	kind, err := findHookKind(args[0])
	if err != nil {
		return err
	}
	target := strings.Join(args[1:], " ")
	s.mu.Lock()
	defer s.mu.Unlock()
	hook := &s.hooks[kind]
	var kept []string
	for _, command := range hook.commands {
		if command != target {
			kept = append(kept, command)
		}
	}
	if len(kept) == len(hook.commands) {
		index, err := strconv.Atoi(target)
		if err != nil || index < 0 || index >= len(kept) {
			return fmt.Errorf("hook: no matching %s hook %q", hookNames[kind], target)
		}
		kept = append(kept[:index], kept[index+1:]...)
	}
	hook.commands = kept
	return nil
}

func (s *Session) clearHooks(args []string) error {
	if len(args) > 1 {
		return tooManyArguments("hook clear")
	}
	first, last := hookKind(0), hookKindCount-1
	if len(args) == 1 {
		kind, err := findHookKind(args[0])
		if err != nil {
			return err
		}
		first, last = kind, kind
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for kind := first; kind <= last; kind++ {
		s.hooks[kind].commands = nil
	}
	return nil
}

func (s *Session) RunPreCmdHooks(ctx context.Context) {
	s.runHooks(ctx, precmdHook, nil)
}

func (s *Session) RunPreExecHooks(ctx context.Context, cmdLine string) {
	s.runHooks(ctx, preexecHook, func() func() { return s.exposeCommandLine(cmdLine) })
}

func (s *Session) exposeCommandLine(cmdLine string) (restore func()) {
	const name = "TBDSH_CMD"
	if s.isSecret(name) {
		return func() {}
	}
	restoreVar := overrideEntry(s.vars, name, cmdLine)
	restoreEnv := overrideEntry(s.env, name, cmdLine)
	return func() {
		restoreVar()
		restoreEnv()
	}
}

func overrideEntry(entries map[string]string, key, value string) (restore func()) {
	old, existed := entries[key]
	entries[key] = value
	return func() {
		if existed {
			entries[key] = old
		} else {
			delete(entries, key)
		}
	}
}

func (s *Session) suspendControlFlow() (resume func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exitRequested, flow := s.exitRequested, s.flow
	s.exitRequested = false
	s.flow = flowNone
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.exitRequested = exitRequested
		if s.flow != flowInterrupt {
			s.flow = flow
		}
	}
}

func (s *Session) RunOnExitHooks(ctx context.Context) {
	defer s.suspendControlFlow()()
	s.runHooks(ctx, onExitHook, nil)
}

func (s *Session) runHooks(ctx context.Context, kind hookKind, prepare func() (restore func())) {
	s.mu.Lock()
	hook := &s.hooks[kind]
	commands := append([]string(nil), hook.commands...)
	if hook.running || len(commands) == 0 {
		s.mu.Unlock()
		return
	}
	hook.running = true
	exitCode, lastTable := s.lastExitCode, s.lastTable
	restore := func() {}
	if prepare != nil {
		restore = prepare()
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		restore()
		s.lastExitCode, s.lastTable = exitCode, lastTable
		hook.running = false
		s.mu.Unlock()
	}()

	for _, command := range commands {
		if res := s.evalScript(ctx, command, stdio{in: s.opts.Stdin, out: s.opts.Stdout, err: s.opts.Stderr}); res.err != nil {
			fmt.Fprintf(s.opts.Stderr, "hook (%s): %v\n", hookNames[kind], res.err)
		}
	}
}
