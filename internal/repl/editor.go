package repl

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

var errLineTooLong = errors.New("input line exceeds 4 MiB")

const (
	defaultMaxHistory = 10000
	maxPipedLineBytes = 4 << 20
	redrawPollMs      = 50
)

type Config struct {
	In                   *os.File
	Out                  *os.File
	PromptFunc           func() string
	RightPromptFunc      func() string
	AsyncRightPromptFunc func(ctx context.Context) string
	CurrentDirFunc       func() string
	Complete             func(line string, cursor int) []Candidate
	NeedsContinuation    func(text string) bool
	Builtins             []string
	Operators            []string
	Keywords             []string
	HistoryPath          string
	NoHistory            bool
	MaxHistory           int
	CommandExists        func(name string) bool
	IsUnitLiteral        func(text string) bool
	ViMode               bool
	AbbrevFunc           func(word string) (string, bool)
	OSCIntegration       bool
}

type Editor struct {
	config  Config
	keys    *keyReader
	screen  *screen
	colors  highlighter
	history *history
	kills   killRing
}

func New(cfg Config) (*Editor, error) {
	cfg = cfg.withDefaults()
	e := &Editor{
		config: cfg,
		keys:   newKeyReader(cfg.In),
		screen: &screen{
			out:  cfg.Out,
			size: func() (int, int, error) { return term.GetSize(int(cfg.Out.Fd())) },
		},
		colors:  newHighlighter(cfg),
		history: &history{path: cfg.HistoryPath, limit: cfg.MaxHistory},
	}
	_ = e.history.sync()
	return e, nil
}

func (c Config) withDefaults() Config {
	if c.In == nil {
		c.In = os.Stdin
	}
	if c.Out == nil {
		c.Out = os.Stdout
	}
	if c.MaxHistory <= 0 {
		c.MaxHistory = defaultMaxHistory
	}
	if c.NoHistory {
		c.HistoryPath = ""
	} else if c.HistoryPath == "" {
		c.HistoryPath = DefaultHistoryPath()
	}
	if c.PromptFunc == nil {
		c.PromptFunc = func() string {
			cwd, _ := os.Getwd()
			return DefaultPrompt(cwd, 0)
		}
	}
	if c.RightPromptFunc == nil {
		c.RightPromptFunc = func() string { return "" }
	}
	if c.CurrentDirFunc == nil {
		c.CurrentDirFunc = func() string { return "" }
	}
	if c.Complete == nil {
		builtins := c.Builtins
		c.Complete = func(line string, cursor int) []Candidate {
			return completeCommandsAndPaths(line, cursor, builtins)
		}
	}
	if c.NeedsContinuation == nil {
		c.NeedsContinuation = func(string) bool { return false }
	}
	if c.CommandExists == nil {
		c.CommandExists = commandExists
	}
	if c.IsUnitLiteral == nil {
		c.IsUnitLiteral = func(string) bool { return false }
	}
	if c.AbbrevFunc == nil {
		c.AbbrevFunc = func(string) (string, bool) { return "", false }
	}
	return c
}

func (e *Editor) Close() error {
	return nil
}

func (e *Editor) ReadLine() (string, error) {
	if !term.IsTerminal(int(e.config.In.Fd())) {
		return e.readPipedLine()
	}
	raw, err := enterRawMode(e.config.In, e.config.Out)
	if err != nil {
		return e.readPipedLine()
	}
	defer raw.leave()
	return e.readLineInteractive()
}

func (e *Editor) readLineInteractive() (string, error) {
	s := e.newLineSession()
	defer s.close()
	s.beginPrompt()
	for s.outcome == nil {
		ev, err := s.nextKey()
		if err != nil {
			s.handleReadError(err)
		} else if s.handleKey(ev) {
			s.render()
		}
	}
	return s.outcome.line, s.outcome.err
}

func (e *Editor) readPipedLine() (string, error) {
	var line []byte
	length := 0
	next := make([]byte, 1)
	for {
		n, err := e.config.In.Read(next)
		if n == 1 {
			length++
			if next[0] == '\n' {
				break
			}
			if len(line) <= maxPipedLineBytes {
				line = append(line, next[0])
			}
		}
		if errors.Is(err, io.EOF) && length > 0 {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if len(line) > maxPipedLineBytes {
		return "", errLineTooLong
	}
	return strings.TrimSuffix(string(line), "\r"), nil
}

func commandExists(name string) bool {
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator) {
		info, err := os.Stat(expandTilde(name))
		return err == nil && !info.IsDir()
	}
	_, err := exec.LookPath(name)
	return err == nil
}
