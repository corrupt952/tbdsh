package engine

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	maxEnvApplyBytes = 4 << 20
	maxEnvTxStack    = 128
	csvAnyFieldCount = -1
)

type envPrevEntry struct {
	key        string
	existed    bool
	oldVal     string
	wasVar     bool
	oldVarVal  string
	oldTableOf *table.Table
}

type envTxFrame struct {
	dir     string
	scoped  bool
	entries []envPrevEntry
}

type envApplyOp struct {
	key   string
	set   bool
	value string
}

type envChange struct {
	key    string
	action string
	scoped bool
}

var envChangeSchema = rowSchema[envChange]{
	strColumn("key", func(c envChange) string { return c.key }),
	strColumn("action", func(c envChange) string { return c.action }),
	boolColumn("scoped", func(c envChange) bool { return c.scoped }),
}

func validateEnvKey(command, k string) error {
	if k == "" {
		return fmt.Errorf("%s: invalid empty key", command)
	}
	if strings.ContainsRune(k, '=') {
		return fmt.Errorf("%s: invalid key %q: must not contain '='", command, k)
	}
	if strings.ContainsRune(k, '\x00') {
		return fmt.Errorf("%s: invalid key %q: must not contain NUL byte", command, k)
	}
	return nil
}

func parseEnvApplyOps(raw []byte, format string) ([]envApplyOp, error) {
	kind := strings.ToLower(strings.TrimSpace(format))
	switch kind {
	case "", "auto", "nu", "json":
	default:
		return nil, fmt.Errorf("env-apply: unknown format %q (use auto|nu|json)", format)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	looksJSON := trimmed[0] == '{' || trimmed[0] == '['
	if kind == "json" || (kind != "nu" && looksJSON) {
		if trimmed[0] == '[' {
			return parseEnvApplyJSONArray(trimmed)
		}
		return parseEnvApplyJSONObject(trimmed)
	}
	return parseEnvApplyNuCSV(raw)
}

func parseEnvApplyJSONArray(data []byte) ([]envApplyOp, error) {
	var items []struct {
		Op     string  `json:"op"`
		Action string  `json:"action"`
		Key    string  `json:"key"`
		Value  *string `json:"value"`
	}
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("env-apply: invalid JSON array: %w", err)
	}
	ops := make([]envApplyOp, 0, len(items))
	for _, item := range items {
		if err := validateEnvKey("env-apply", item.Key); err != nil {
			return nil, err
		}
		op := strings.ToLower(strings.TrimSpace(item.Op))
		if op == "" {
			op = strings.ToLower(strings.TrimSpace(item.Action))
		}
		switch op {
		case "set":
			value := ""
			if item.Value != nil {
				value = *item.Value
			}
			ops = append(ops, envApplyOp{key: item.Key, set: true, value: value})
		case "hide", "unset", "delete", "remove":
			ops = append(ops, envApplyOp{key: item.Key})
		default:
			return nil, fmt.Errorf("env-apply: unknown JSON op %q for key %q (expected set or hide)", op, item.Key)
		}
	}
	return ops, nil
}

func parseEnvApplyJSONObject(data []byte) ([]envApplyOp, error) {
	var updates map[string]*string
	if err := json.Unmarshal(data, &updates); err != nil {
		return nil, fmt.Errorf("env-apply: invalid JSON object: %w", err)
	}
	if updates == nil {
		return nil, errors.New("env-apply: expected JSON object, got null")
	}
	ops := make([]envApplyOp, 0, len(updates))
	for key, value := range updates {
		if err := validateEnvKey("env-apply", key); err != nil {
			return nil, err
		}
		op := envApplyOp{key: key, set: value != nil}
		if value != nil {
			op.value = *value
		}
		ops = append(ops, op)
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].key < ops[j].key })
	return ops, nil
}

func parseEnvApplyNuCSV(raw []byte) ([]envApplyOp, error) {
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = csvAnyFieldCount
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("env-apply: invalid nu CSV: %w", err)
	}
	var ops []envApplyOp
	for _, rec := range records {
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		op := strings.ToLower(strings.TrimSpace(rec[0]))
		switch op {
		case "set":
			if len(rec) != 3 {
				return nil, fmt.Errorf("env-apply: nu CSV 'set' requires 3 fields (set,key,value), got %d", len(rec))
			}
			ops = append(ops, envApplyOp{key: rec[1], set: true, value: rec[2]})
		case "hide", "unset":
			if len(rec) != 2 && len(rec) != 3 {
				return nil, fmt.Errorf("env-apply: nu CSV %q requires 2 or 3 fields (%s,key), got %d", op, op, len(rec))
			}
			ops = append(ops, envApplyOp{key: rec[1]})
		default:
			return nil, fmt.Errorf("env-apply: unknown nu CSV op %q (expected set or hide)", rec[0])
		}
		if err := validateEnvKey("env-apply", rec[1]); err != nil {
			return nil, err
		}
	}
	return ops, nil
}

type envApplyRequest struct {
	scoped   bool
	quiet    bool
	noTx     bool
	format   string
	payloads []string
}

func parseEnvApplyArgs(args []string) (envApplyRequest, error) {
	var req envApplyRequest
	var err error
	flags := newFlagSet("env-apply")
	flags.stopAtOperand = true
	flags.toggle(&req.scoped, "--scoped")
	flags.toggle(&req.quiet, "-q", "--quiet")
	flags.toggle(&req.noTx, "--no-tx")
	flags.text(&req.format, "-f", "--format")
	if req.payloads, err = flags.parse(args); err != nil {
		return req, err
	}
	if req.scoped && req.noTx {
		return req, errors.New("env-apply: --scoped and --no-tx cannot be used together")
	}
	if len(req.payloads) > 1 {
		return req, errors.New("env-apply: usage: env-apply [--scoped] [--no-tx] [-q|--quiet] [--format auto|nu|json] [payload]")
	}
	return req, nil
}

func (r envApplyRequest) payload(stdin io.Reader) ([]byte, error) {
	var raw []byte
	if len(r.payloads) == 1 {
		raw = []byte(r.payloads[0])
	} else if stdin != nil {
		var err error
		if raw, err = io.ReadAll(io.LimitReader(stdin, maxEnvApplyBytes+1)); err != nil {
			return nil, fmt.Errorf("env-apply: read stdin: %w", err)
		}
	}
	if len(raw) > maxEnvApplyBytes {
		return nil, fmt.Errorf("env-apply: input exceeds %d bytes limit", maxEnvApplyBytes)
	}
	return raw, nil
}

func (s *Session) builtinEnvApply(args []string, stdin io.Reader) (*table.Table, error) {
	req, err := parseEnvApplyArgs(args)
	if err != nil {
		return nil, err
	}
	raw, err := req.payload(stdin)
	if err != nil {
		return nil, err
	}
	ops, err := parseEnvApplyOps(raw, req.format)
	if err != nil {
		return nil, err
	}
	changes := s.applyEnvOps(ops, req)
	if req.quiet {
		return nil, nil
	}
	return envChangeSchema.build(changes), nil
}

func (s *Session) applyEnvOps(ops []envApplyOp, req envApplyRequest) []envChange {
	frame := envTxFrame{scoped: req.scoped}
	if !req.noTx && len(ops) > 0 {
		frame.dir = resolveCleanPath(s.Cwd())
	}
	changes := make([]envChange, 0, len(ops))
	saved := make(map[string]bool, len(ops))

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownEnv()
	s.ownVars()
	s.ownTableVars()
	for _, op := range ops {
		change := envChange{key: op.key, action: "unset", scoped: req.scoped}
		if _, isSecret := s.secrets[op.key]; isSecret {
			change.action = "skipped_secret"
			changes = append(changes, change)
			continue
		}
		if !saved[op.key] {
			saved[op.key] = true
			frame.entries = append(frame.entries, s.snapshotVariableLocked(op.key))
		}
		delete(s.vars, op.key)
		delete(s.tableVars, op.key)
		if op.set {
			s.env[op.key] = op.value
			change.action = "set"
		} else {
			delete(s.env, op.key)
		}
		changes = append(changes, change)
	}
	if !req.noTx && len(frame.entries) > 0 {
		s.envTxStack = append(s.envTxStack, frame)
		if excess := len(s.envTxStack) - maxEnvTxStack; excess > 0 {
			s.envTxStack = s.envTxStack[excess:]
		}
	}
	return changes
}

func (s *Session) snapshotVariableLocked(key string) envPrevEntry {
	entry := envPrevEntry{key: key, oldTableOf: s.tableVars[key]}
	entry.oldVal, entry.existed = s.env[key]
	entry.oldVarVal, entry.wasVar = s.vars[key]
	return entry
}

func (s *Session) builtinEnvRollback() (*table.Table, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.envTxStack) == 0 {
		return nil, errors.New("env-rollback: no transaction frame to roll back")
	}
	last := len(s.envTxStack) - 1
	frame := s.envTxStack[last]
	s.envTxStack = s.envTxStack[:last]
	return envChangeSchema.build(s.restoreEnvFrameLocked(frame)), nil
}

func (s *Session) restoreEnvFrameLocked(frame envTxFrame) []envChange {
	s.ownEnv()
	s.ownVars()
	s.ownTableVars()
	changes := make([]envChange, 0, len(frame.entries))
	for _, e := range frame.entries {
		if _, isSecret := s.secrets[e.key]; isSecret {
			continue
		}
		change := envChange{key: e.key, action: "unset", scoped: frame.scoped}
		if e.existed {
			s.env[e.key] = e.oldVal
			change.action = "restored"
		} else {
			delete(s.env, e.key)
		}
		if e.wasVar {
			s.vars[e.key] = e.oldVarVal
		}
		if e.oldTableOf != nil {
			s.tableVars[e.key] = e.oldTableOf
		}
		changes = append(changes, change)
	}
	return changes
}

func (s *Session) rollbackScopedEnv(newCwd string) {
	newResolved := resolveCleanPath(newCwd)
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept, left []envTxFrame
	for _, frame := range s.envTxStack {
		if frame.scoped && !isResolvedPathWithin(newResolved, frame.dir) {
			left = append(left, frame)
		} else {
			kept = append(kept, frame)
		}
	}
	s.envTxStack = kept
	for i := len(left) - 1; i >= 0; i-- {
		s.restoreEnvFrameLocked(left[i])
	}
}

func resolveCleanPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}

func isResolvedPathWithin(path, base string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
