package repl

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func pipedEditor(t *testing.T, content string) (*Editor, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	go func() {
		_, _ = io.WriteString(w, content)
		_ = w.Close()
	}()
	e, err := New(Config{In: r, NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	return e, r
}

func TestReadLine_PipedInput_ReturnsLinesThenEOF(t *testing.T) {
	e, _ := pipedEditor(t, "one\r\n\n日本\tb\nlast")
	defer e.Close()
	for _, want := range []string{"one", "", "日本\tb", "last"} {
		if got, err := e.ReadLine(); err != nil || got != want {
			t.Fatalf("ReadLine = %q, %v, want %q", got, err, want)
		}
	}
	for i := 0; i < 2; i++ {
		if got, err := e.ReadLine(); got != "" || !errors.Is(err, io.EOF) {
			t.Fatalf("ReadLine at end = %q, %v, want EOF", got, err)
		}
	}
}

func TestReadLine_PipedInput_LeavesLaterLinesForCommands(t *testing.T) {
	e, in := pipedEditor(t, "cat\nfor the command\n")
	if got, err := e.ReadLine(); err != nil || got != "cat" {
		t.Fatalf("ReadLine = %q, %v", got, err)
	}
	rest, err := io.ReadAll(in)
	if err != nil || string(rest) != "for the command\n" {
		t.Fatalf("left in the pipe = %q, %v", rest, err)
	}
}

func TestReadLine_PipedLineOverLimit_ReportsOnceAndContinues(t *testing.T) {
	e, _ := pipedEditor(t, strings.Repeat("x", maxPipedLineBytes+1)+"\nnext\n")
	if got, err := e.ReadLine(); err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("ReadLine = %d bytes, %v, want an error", len(got), err)
	}
	if got, err := e.ReadLine(); err != nil || got != "next" {
		t.Fatalf("ReadLine after the long line = %q, %v, want next", got, err)
	}
}
