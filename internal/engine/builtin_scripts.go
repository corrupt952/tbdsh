package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
)

var scriptBuiltins = []builtinSpec{
	{
		name:     "source",
		aliases:  []string{"."},
		category: categoryShell,
		summary:  "run a script file in this session",
		readOnly: readOnlyAllowed,
		run:      runSource,
	},
	{
		name:     "eval",
		category: categoryShell,
		summary:  "run arguments as a script",
		flags:    takesRawArguments,
		readOnly: readOnlyAllowed,
		run:      runEval,
	},
	{
		name:     "break",
		category: categoryShell,
		summary:  "leave the loop",
		readOnly: readOnlyAllowed,
		run:      stopsLoop(errLoopBreak),
	},
	{
		name:     "continue",
		category: categoryShell,
		summary:  "start the next loop iteration",
		readOnly: readOnlyAllowed,
		run:      stopsLoop(errLoopContinue),
	},
	{
		name:     "return",
		category: categoryShell,
		summary:  "leave the function",
		readOnly: readOnlyAllowed,
		run:      runReturn,
	},
	{
		name:     "exit",
		category: categoryShell,
		summary:  "leave the shell",
		readOnly: readOnlyAllowed,
		run:      runExit,
	},
}

func (s *Session) runScript(ctx context.Context, src string, call builtinCall) builtinResult {
	return builtinResult(s.evalScript(ctx, src, stdio{in: call.stdin, out: call.stdout, err: call.stderr}))
}

func runSource(ctx context.Context, s *Session, call builtinCall) builtinResult {
	if len(call.args) < 1 {
		return failed(errors.New("source: missing file path"))
	}
	data, err := os.ReadFile(s.resolvePath(call.args[0]))
	if err != nil {
		return failed(fmt.Errorf("source: %w", err))
	}
	if len(call.args) > 1 {
		defer s.replacePositionalArgs(call.args[1:])()
	}
	s.mu.Lock()
	outerFlow := s.flow
	s.flow = flowNone
	s.mu.Unlock()
	res := s.runScript(ctx, string(data), call)
	s.mu.Lock()
	if s.flow == flowReturn {
		res.code = s.returnCode
		s.flow = outerFlow
	}
	s.mu.Unlock()
	return res
}

func (s *Session) replacePositionalArgs(args []string) (restore func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.posArgs
	s.posArgs = append([]string(nil), args...)
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.posArgs = old
	}
}

func runEval(ctx context.Context, s *Session, call builtinCall) builtinResult {
	if len(call.args) == 0 {
		return exitStatus(0)
	}
	return s.runScript(ctx, call.argText(), call)
}

func stopsLoop(signal error) builtinFunc {
	return func(_ context.Context, _ *Session, call builtinCall) builtinResult {
		if len(call.args) > 1 || (len(call.args) == 1 && call.args[0] != "1") {
			fmt.Fprintf(call.stderr, "%s: loop levels are not supported, got %q\n", call.name, call.argText())
			return exitStatus(1)
		}
		return builtinResult{printed: true, err: signal}
	}
}

const nonNumericStatus = 2

func (s *Session) exitArgument(call builtinCall) (code int, leaves bool) {
	switch {
	case len(call.args) == 0:
		return s.LastExitCode(), true
	case len(call.args) > 1:
		return reportFailure(call.stderr, tooManyArguments(call.name)), false
	}
	code, err := strconv.Atoi(call.args[0])
	if err != nil {
		fmt.Fprintf(call.stderr, "%s: numeric argument required, got %q\n", call.name, call.args[0])
		return nonNumericStatus, true
	}
	return code, true
}

func runReturn(_ context.Context, s *Session, call builtinCall) builtinResult {
	code, leaves := s.exitArgument(call)
	if !leaves {
		return exitStatus(code)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flow = flowReturn
	s.returnCode = code
	return exitStatus(code)
}

func runExit(_ context.Context, s *Session, call builtinCall) builtinResult {
	code, leaves := s.exitArgument(call)
	if !leaves {
		return exitStatus(code)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flow = flowExit
	s.exitRequested = true
	s.exitCode = code
	return exitStatus(code)
}
