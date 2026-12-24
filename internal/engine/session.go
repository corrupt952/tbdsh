package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	rnet "github.com/corrupt952/tbdsh/internal/net"
	"github.com/corrupt952/tbdsh/internal/repl"
	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

type Options struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Interactive bool
	Format      string
	RawUnits    bool
	ShowStats   bool
	MaxRows     int
	PosArgs     []string
	Arg0        string
	// DescribeCommand returns the text that results shows for a command line, without its secrets.
	DescribeCommand func(src string) string
}

type Result struct {
	Table    *table.Table
	ExitCode int
	Printed  bool
	Elapsed  time.Duration
	Rows     int
	Err      error
}

type nodeEntry struct {
	name   string
	addr   string
	tlsCfg rnet.TLSConfig
	lease  string
}

type userFunc struct {
	params []string
	body   []syntax.Stmt
}

type flowControl int

const (
	flowNone flowControl = iota
	flowReturn
	flowExit
	flowInterrupt
)

var (
	errLoopBreak    = errors.New("break")
	errLoopContinue = errors.New("continue")
)

type scriptState struct {
	lastExitCode  int
	readOnlyDepth int
	flow          flowControl
	returnCode    int
	exitRequested bool
	exitCode      int
}

type cowBits uint8

const (
	cowEnv cowBits = 1 << iota
	cowVars
	cowTableVars
	cowSecrets
	cowAliases
	cowAbbrs
	cowFuncs
	cowNodes
	cowAll cowBits = 0xff
)

type Session struct {
	mu   sync.Mutex
	opts Options
	variables
	scriptState
	jobTable
	customCompletion
	hooks     sessionHooks
	cwd       string
	dirStack  []string
	aliases   map[string]string
	abbrs     map[string]string
	funcs     map[string]*userFunc
	nodes     map[string]nodeEntry
	history   []repl.HistoryEntry
	lastTable *table.Table
	results   keptResults
	cow       cowBits
}

func NewSession(opts Options) *Session {
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	opts.Stdout, opts.Stderr = shareableOutputs(opts.Stdout, opts.Stderr)
	if opts.Format == "" {
		opts.Format = "table"
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	s := &Session{
		opts:      opts,
		variables: inheritedVariables(opts.Arg0, opts.PosArgs),
		cwd:       cwd,
		aliases:   make(map[string]string),
		abbrs:     make(map[string]string),
		funcs:     make(map[string]*userFunc),
		nodes:     make(map[string]nodeEntry),
	}
	if _, ok := s.env["PWD"]; !ok {
		s.env["PWD"] = cwd
	}
	return s
}

func (s *Session) subshell(std stdio) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	opts := s.opts
	opts.Stdin, opts.Stdout, opts.Stderr = std.in, std.out, std.err
	opts.Interactive = false
	if std.out != s.opts.Stdout {
		opts.MaxRows = 0
	}
	return &Session{
		opts:        opts,
		variables:   s.forSubshell(),
		scriptState: scriptState{lastExitCode: s.lastExitCode, readOnlyDepth: s.readOnlyDepth},
		jobTable:    jobTable{lastBGPID: s.lastBGPID},
		cwd:         s.cwd,
		aliases:     copyMap(s.aliases),
		abbrs:       copyMap(s.abbrs),
		funcs:       copyMap(s.funcs),
		nodes:       copyMap(s.nodes),
		lastTable:   s.lastTable,
		results:     s.results,
	}
}

func (s *Session) cmdSubSession() *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &Session{
		opts:        s.opts,
		variables:   s.forCmdSub(),
		scriptState: scriptState{lastExitCode: s.lastExitCode, readOnlyDepth: s.readOnlyDepth},
		jobTable:    jobTable{lastBGPID: s.lastBGPID},
		cwd:         s.cwd,
		aliases:     s.aliases,
		abbrs:       s.abbrs,
		funcs:       s.funcs,
		nodes:       s.nodes,
		lastTable:   s.lastTable,
		results:     s.results,
		cow:         cowAll,
	}
}

func (s *Session) ownEnv() {
	if s.cow&cowEnv != 0 {
		s.env = copyMap(s.env)
		s.cow &^= cowEnv
	}
	s.cachedEnv = nil
}

func (s *Session) ownVars() {
	if s.cow&cowVars != 0 {
		s.vars = copyMap(s.vars)
		s.cow &^= cowVars
	}
}

func (s *Session) ownTableVars() {
	if s.cow&cowTableVars != 0 {
		s.tableVars = copyMap(s.tableVars)
		s.cow &^= cowTableVars
	}
}

func (s *Session) ownSecrets() {
	if s.cow&cowSecrets != 0 {
		s.secrets = copyMap(s.secrets)
		s.cow &^= cowSecrets
	}
	s.cachedEnv = nil
}

func (s *Session) ownAliases() {
	if s.cow&cowAliases != 0 {
		s.aliases = copyMap(s.aliases)
		s.cow &^= cowAliases
	}
}

func (s *Session) ownAbbrs() {
	if s.cow&cowAbbrs != 0 {
		s.abbrs = copyMap(s.abbrs)
		s.cow &^= cowAbbrs
	}
}

func (s *Session) ownFuncs() {
	if s.cow&cowFuncs != 0 {
		s.funcs = copyMap(s.funcs)
		s.cow &^= cowFuncs
	}
}

func (s *Session) ownNodes() {
	if s.cow&cowNodes != 0 {
		s.nodes = copyMap(s.nodes)
		s.cow &^= cowNodes
	}
}

func (s *Session) isInterrupted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flow == flowInterrupt
}

func (s *Session) interruptScript() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flow = flowInterrupt
}

func (s *Session) Close() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if s.opts.Interactive {
		cancel()
	}
	s.finishShellJobs(ctx)
}

func (s *Session) Cwd() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cwd
}

func (s *Session) LastTable() *table.Table {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastTable
}

func (s *Session) LastExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastExitCode
}

func (s *Session) BuiltinNames() []string {
	return s.builtinNamesList()
}

func (s *Session) SetHistory(h []repl.HistoryEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append([]repl.HistoryEntry(nil), h...)
}

func (s *Session) History() []repl.HistoryEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]repl.HistoryEntry(nil), s.history...)
}

func (s *Session) RegisterNode(name, addr string, tlsCfg rnet.TLSConfig, lease string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownNodes()
	s.nodes[name] = nodeEntry{name: name, addr: addr, tlsCfg: tlsCfg, lease: lease}
}

func (s *Session) IsExitRequested() (bool, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitRequested, s.exitCode
}

func (s *Session) Exec(ctx context.Context, src string) Result {
	start := time.Now()
	out := s.evaluate(ctx, src, stdio{in: s.opts.Stdin, out: s.opts.Stdout, err: s.opts.Stderr})
	res := Result{
		Table:    out.table,
		ExitCode: out.code,
		Printed:  out.printed,
		Elapsed:  time.Since(start),
		Err:      out.err,
	}
	if out.table != nil {
		res.Rows = out.table.RowCount()
	}
	if out.hasUnprintedTable() {
		if res.Err = s.printTable(s.opts.Stdout, out.table); res.Err == nil {
			res.Printed = true
		} else if res.ExitCode == 0 {
			res.ExitCode = 1
		}
	}
	if s.opts.ShowStats && out.table != nil && out.err == nil {
		fmt.Fprintf(s.opts.Stderr, "(%d rows in %s)\n", res.Rows, res.Elapsed.Round(time.Microsecond))
	}
	return res
}

func (s *Session) EvalString(ctx context.Context, src string) (*table.Table, int, error) {
	out := s.evaluate(ctx, src, stdio{in: s.opts.Stdin, out: io.Discard, err: s.opts.Stderr})
	return out.table, out.code, out.err
}

func (s *Session) evaluate(ctx context.Context, src string, std stdio) outcome {
	s.mu.Lock()
	s.flow = flowNone
	s.mu.Unlock()
	out := s.evalScript(ctx, src, std)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flow == flowInterrupt {
		out.code = exitInterrupted
	}
	s.lastExitCode = out.code
	if out.err == nil && out.table != nil {
		s.rememberResult(src, out.table)
	}
	return out
}

func (s *Session) EvalNodeQuery(ctx context.Context, ops []string, payload []byte) ([]byte, int, error) {
	var out outcome
	if len(payload) > 0 {
		input, err := table.DecodeBinary(payload)
		if err != nil {
			return nil, 1, err
		}
		out.table = input
	}
	for _, op := range ops {
		if strings.TrimSpace(op) == "" {
			continue
		}
		cmd, err := syntax.ParseCommand(op)
		if err != nil {
			return nil, 2, err
		}
		out = s.execCommand(ctx, &stage{cmd: cmd}, stageInput{table: out.table}, stdio{out: io.Discard, err: io.Discard})
		if out.err != nil {
			return nil, out.code, out.err
		}
	}
	if out.table == nil {
		out.table = table.New()
	}
	return out.table.EncodeBinary(), out.code, nil
}

func (s *Session) isReadOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readOnlyDepth > 0
}

func (s *Session) resolvePath(p string) string {
	p = s.expandTilde(p)
	if p == "" {
		return s.Cwd()
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(s.Cwd(), p))
}

func (s *Session) expandTilde(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home := s.getEnv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	return filepath.Join(home, p[2:])
}
