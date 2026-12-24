package repl

import (
	"bufio"
	"io"
	"os"
	"testing"
)

const (
	keysUp           = "\x1b[A"
	keysDown         = "\x1b[B"
	keysRight        = "\x1b[C"
	keysLeft         = "\x1b[D"
	keysEsc          = "\x1b\x1b"
	keysAltEnter     = "\x1b\r"
	keysAltLeft      = "\x1bb"
	keysAltRight     = "\x1bf"
	keysAltBackspace = "\x1b\x7f"
	keysAltD         = "\x1bd"
	keysAltT         = "\x1bt"
	keysAltY         = "\x1by"
	keysShiftTab     = "\x1b[Z"
	keysCtrlC        = "\x03"
	keysCtrlD        = "\x04"
	keysCtrlG        = "\x07"
	keysCtrlK        = "\x0b"
	keysCtrlL        = "\x0c"
	keysCtrlO        = "\x0f"
	keysCtrlR        = "\x12"
	keysCtrlT        = "\x14"
	keysCtrlW        = "\x17"
	keysCtrlY        = "\x19"
	keysUndo         = "\x1f"
	keysPasteStart   = "\x1b[200~"
	keysPasteEnd     = "\x1b[201~"
)

type typedStep struct {
	keys  string
	after func()
}

type typist struct {
	t      *testing.T
	editor *Editor
	screen *virtualTerminal
	input  *os.File
	output *os.File
	played int64
	steps  []typedStep
	next   int
}

func newTypist(t *testing.T, width, height int, cfg Config) *typist {
	t.Helper()
	input, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := writeEnd.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := os.CreateTemp(t.TempDir(), "terminal-*")
	if err != nil {
		t.Fatal(err)
	}
	cfg.In = input
	cfg.Out = output
	cfg.NoHistory = true
	if cfg.PromptFunc == nil {
		cfg.PromptFunc = func() string { return "> " }
	}
	if cfg.CommandExists == nil {
		cfg.CommandExists = func(string) bool { return true }
	}
	editor, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ty := &typist{
		t:      t,
		editor: editor,
		screen: newVirtualTerminal(t, width, height),
		input:  input,
		output: output,
	}
	t.Cleanup(ty.close)
	editor.keys.buffered = bufio.NewReaderSize(ty, 4096)
	editor.screen.size = func() (int, int, error) { return ty.screen.width, ty.screen.height, nil }
	return ty
}

func (ty *typist) close() {
	_ = ty.input.Close()
	_ = ty.output.Close()
}

func (ty *typist) remember(commands ...string) {
	for _, command := range commands {
		ty.editor.AddHistoryRecord(HistoryEntry{Command: command})
	}
}

func (ty *typist) press(keys string, after func()) {
	ty.steps = append(ty.steps, typedStep{keys: keys, after: after})
}

func (ty *typist) Read(p []byte) (int, error) {
	ty.playOutput()
	if ty.next > 0 {
		if after := ty.steps[ty.next-1].after; after != nil {
			after()
		}
	}
	if ty.next == len(ty.steps) {
		return 0, io.EOF
	}
	keys := ty.steps[ty.next].keys
	if len(keys) > len(p) {
		ty.t.Fatalf("step of %d bytes exceeds the read buffer", len(keys))
	}
	ty.next++
	return copy(p, keys), nil
}

func (ty *typist) playOutput() {
	ty.t.Helper()
	info, err := ty.output.Stat()
	if err != nil {
		ty.t.Fatal(err)
	}
	data := make([]byte, info.Size()-ty.played)
	if _, err := ty.output.ReadAt(data, ty.played); err != nil && err != io.EOF {
		ty.t.Fatal(err)
	}
	ty.played = info.Size()
	ty.screen.play(string(data))
}

func (ty *typist) readLine() (string, error) {
	ty.t.Helper()
	line, err := ty.editor.readLineInteractive()
	ty.playOutput()
	return line, err
}

func (ty *typist) expectLine(want string) {
	ty.t.Helper()
	line, err := ty.readLine()
	if err != nil {
		ty.t.Fatalf("readLine: %v", err)
	}
	if line != want {
		ty.t.Fatalf("line = %q, want %q", line, want)
	}
}

func typeLine(t *testing.T, cfg Config, history []string, keys ...string) string {
	t.Helper()
	ty := newTypist(t, 80, 24, cfg)
	ty.remember(history...)
	for _, k := range keys {
		ty.press(k, nil)
	}
	line, err := ty.readLine()
	if err != nil {
		t.Fatalf("readLine: %v", err)
	}
	return line
}
