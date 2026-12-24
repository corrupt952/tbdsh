package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var directoryBuiltins = []builtinSpec{
	{
		name:      "cd",
		category:  categoryShell,
		summary:   "change directory",
		readOnly:  readOnlyAllowed,
		arguments: directoryArguments,
		operands:  atMost(1),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinCd(ctx, call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "z",
		category: categoryShell,
		summary:  "jump to a frequently visited directory",
		flags:    acceptsFlags("-l"),
		readOnly: readOnlyAllowed,
		completions: hintedValues{
			{"-l", "list ranked frecency directories"},
			{"-", "jump to previous directory"},
		},
		columns: zSchema.columns(),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return tableOrStatus(s.builtinZ(call.args, call.stdout, call.stderr))
		},
	},
	{
		name:      "pwd",
		category:  categoryShell,
		summary:   "print the current directory",
		installed: whenUnsupported(nil),
		readOnly:  readOnlyAllowed,
		operands:  atMost(0),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			fmt.Fprintln(call.stdout, s.Cwd())
			return exitStatus(0)
		},
	},
	{
		name:     "pushd",
		category: categoryShell,
		summary:  "change directory and remember the old one",
		readOnly: readOnlyAllowed,
		operands: atMost(1),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinPushd(ctx, call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "popd",
		category: categoryShell,
		summary:  "return to the last remembered directory",
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinPopd(ctx, call.stdout, call.stderr))
		},
	},
	{
		name:     "dirs",
		category: categoryShell,
		summary:  "print the directory stack",
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinDirs(call.stdout))
		},
	},
}

func (s *Session) homeDir() string {
	if home := s.getEnv("HOME"); home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func (s *Session) changeDirectory(ctx context.Context, command, target string, announce, stderr io.Writer) int {
	info, err := os.Stat(target)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", command, err)
		return 1
	}
	if !info.IsDir() {
		fmt.Fprintf(stderr, "%s: %s: not a directory\n", command, target)
		return 1
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = filepath.Clean(target)
	}
	if announce != nil {
		fmt.Fprintln(announce, abs)
	}
	s.mu.Lock()
	s.ownEnv()
	s.env["OLDPWD"] = s.cwd
	s.env["PWD"] = abs
	s.cwd = abs
	s.mu.Unlock()
	if err := s.recordDirVisit(abs); err != nil {
		fmt.Fprintf(stderr, "%s: directory history not saved: %v\n", command, err)
	}
	s.rollbackScopedEnv(abs)
	s.runHooks(ctx, chpwdHook, nil)
	return 0
}

func (s *Session) returnToOldDirectory(ctx context.Context, command string, stdout, stderr io.Writer) int {
	target := s.getEnv("OLDPWD")
	if target == "" {
		fmt.Fprintf(stderr, "%s: OLDPWD not set\n", command)
		return 1
	}
	return s.changeDirectory(ctx, command, target, stdout, stderr)
}

func (s *Session) builtinCd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 0:
		return s.changeDirectory(ctx, "cd", s.homeDir(), nil, stderr)
	case args[0] == "-":
		return s.returnToOldDirectory(ctx, "cd", stdout, stderr)
	default:
		return s.changeDirectory(ctx, "cd", s.resolvePath(args[0]), nil, stderr)
	}
}

func (s *Session) builtinPushd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "pushd: missing directory")
		return 1
	}
	old := s.Cwd()
	if rc := s.builtinCd(ctx, args, stdout, stderr); rc != 0 {
		return rc
	}
	s.mu.Lock()
	s.dirStack = append(s.dirStack, old)
	s.mu.Unlock()
	return s.builtinDirs(stdout)
}

func (s *Session) builtinPopd(ctx context.Context, stdout, stderr io.Writer) int {
	s.mu.Lock()
	if len(s.dirStack) == 0 {
		s.mu.Unlock()
		fmt.Fprintln(stderr, "popd: directory stack empty")
		return 1
	}
	target := s.dirStack[len(s.dirStack)-1]
	s.dirStack = s.dirStack[:len(s.dirStack)-1]
	s.mu.Unlock()
	if rc := s.builtinCd(ctx, []string{target}, stdout, stderr); rc != 0 {
		return rc
	}
	return s.builtinDirs(stdout)
}

func (s *Session) builtinDirs(stdout io.Writer) int {
	s.mu.Lock()
	dirs := []string{s.cwd}
	for i := len(s.dirStack) - 1; i >= 0; i-- {
		dirs = append(dirs, s.dirStack[i])
	}
	s.mu.Unlock()
	fmt.Fprintln(stdout, strings.Join(dirs, " "))
	return 0
}
