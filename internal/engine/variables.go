package engine

import (
	"context"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

type localSave struct {
	val     string
	existed bool
}

type variables struct {
	env         map[string]string
	cachedEnv   []string
	vars        map[string]string
	tableVars   map[string]*table.Table
	secrets     map[string]string
	arg0        string
	posArgs     []string
	localFrames []map[string]localSave
	envTxStack  []envTxFrame
}

func inheritedVariables(arg0 string, posArgs []string) variables {
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		if name, value, ok := strings.Cut(entry, "="); ok && name != "" {
			env[name] = value
		}
	}
	return variables{
		env:       env,
		vars:      make(map[string]string),
		tableVars: make(map[string]*table.Table),
		secrets:   make(map[string]string),
		arg0:      arg0,
		posArgs:   append([]string(nil), posArgs...),
	}
}

func (v *variables) forSubshell() variables {
	return variables{
		env:       copyMap(v.env),
		vars:      copyMap(v.vars),
		tableVars: copyMap(v.tableVars),
		secrets:   copyMap(v.secrets),
		arg0:      v.arg0,
		posArgs:   append([]string(nil), v.posArgs...),
	}
}

func (v *variables) forCmdSub() variables {
	return variables{
		env:       v.env,
		cachedEnv: v.cachedEnv,
		vars:      v.vars,
		tableVars: v.tableVars,
		secrets:   v.secrets,
		arg0:      v.arg0,
		posArgs:   v.posArgs,
	}
}

func copyMap[V any](src map[string]V) map[string]V {
	dst := make(map[string]V, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func (v *variables) isSecret(name string) bool {
	_, ok := v.secrets[name]
	return ok
}

func (v *variables) lookup(name string) (string, bool) {
	if v.isSecret(name) {
		return "", false
	}
	if value, ok := v.vars[name]; ok {
		return value, true
	}
	value, ok := v.env[name]
	return value, ok
}

func (s *Session) SetArg0(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.arg0 = name
}

func (s *Session) SetPosArgs(args []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.posArgs = append([]string(nil), args...)
}

func (s *Session) positionalArgs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.posArgs...)
}

func (s *Session) Env() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.env))
	for name, value := range s.env {
		if !s.isSecret(name) {
			out[name] = value
		}
	}
	return out
}

func (s *Session) GetEnv(name string) string {
	return s.getEnv(name)
}

func (s *Session) getEnv(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isSecret(name) {
		return ""
	}
	return s.env[name]
}

func (s *Session) SetEnv(name, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.isSecret(name) {
		s.ownEnv()
		s.env[name] = value
	}
}

func (s *Session) UnsetEnv(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.isSecret(name) {
		s.ownEnv()
		delete(s.env, name)
	}
}

func (s *Session) setVarInternal(name, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.isSecret(name) {
		s.ownVars()
		s.vars[name] = value
	}
}

func (s *Session) lookupScalarVar(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch name {
	case "?":
		return strconv.Itoa(s.lastExitCode), true
	case "!":
		return s.lastBackgroundJob()
	case "$":
		return strconv.Itoa(os.Getpid()), true
	case "#":
		return strconv.Itoa(len(s.posArgs)), true
	case "0":
		return s.arg0, s.arg0 != ""
	case "@", "*":
		return strings.Join(s.posArgs, " "), len(s.posArgs) > 0
	}
	if len(name) == 1 && name[0] >= '1' && name[0] <= '9' {
		if index := int(name[0] - '1'); index < len(s.posArgs) {
			return s.posArgs[index], true
		}
		return "", false
	}
	return s.lookup(name)
}

func (s *Session) lookupTableVar(name string) (*table.Table, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tbl, ok := s.tableVars[name]; ok {
		return tbl, true
	}
	if id, ok := resultID(name); ok {
		return s.results.find(id)
	}
	return nil, false
}

func (s *Session) buildChildEnv(extra []syntax.Assignment, ctx context.Context) []string {
	if len(extra) == 0 {
		s.mu.Lock()
		if s.cachedEnv != nil {
			cached := s.cachedEnv
			s.mu.Unlock()
			return cached
		}
		out := make([]string, 0, len(s.env))
		for name, value := range s.env {
			if !s.isSecret(name) {
				out = append(out, name+"="+value)
			}
		}
		sort.Strings(out)
		s.cachedEnv = out
		s.mu.Unlock()
		return out
	}
	overrides := make(map[string]string, len(extra))
	for _, a := range extra {
		overrides[a.Key], _ = s.expanding(ctx, s.opts.Stderr, nil).text(a.Value)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	merged := make(map[string]string, len(s.env)+len(overrides))
	for _, layer := range []map[string]string{s.env, overrides} {
		for name, value := range layer {
			if !s.isSecret(name) {
				merged[name] = value
			}
		}
	}
	out := make([]string, 0, len(merged))
	for name, value := range merged {
		out = append(out, name+"="+value)
	}
	sort.Strings(out)
	return out
}
