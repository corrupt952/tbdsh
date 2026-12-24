package engine

import (
	"bytes"
	"io"
	"sync"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/repl"
	"github.com/corrupt952/tbdsh/internal/table"
)

const maxKeptOutputBytes = 8 << 20

// keptOutput passes output to the screen as it arrives and keeps the newest limit bytes.
type keptOutput struct {
	mu       sync.Mutex
	screen   io.Writer
	limit    int
	tail     []byte
	finished bool
}

func (k *keptOutput) Write(p []byte) (int, error) {
	n, err := k.screen.Write(p)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.finished {
		return n, err
	}
	k.tail = append(k.tail, p[:n]...)
	if len(k.tail) > 2*k.limit {
		k.tail = append([]byte(nil), newestLines(k.tail, k.limit)...)
	}
	return n, err
}

func (k *keptOutput) finish() *table.Table {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.finished = true
	text := plainText(newestLines(k.tail, k.limit))
	k.tail = nil
	return formats.TableFromLines(text)
}

func newestLines(text []byte, limit int) []byte {
	if len(text) <= limit {
		return text
	}
	cut := len(text) - limit
	if text[cut-1] == '\n' {
		return text[cut:]
	}
	text = text[cut:]
	if end := bytes.IndexByte(text, '\n'); end >= 0 {
		return text[end+1:]
	}
	return text
}

func plainText(text []byte) []byte {
	if bytes.IndexByte(text, '\x1b') >= 0 {
		text = []byte(repl.StripANSI(string(text)))
	}
	if bytes.IndexByte(text, '\r') < 0 {
		return text
	}
	lines := bytes.Split(text, []byte("\n"))
	for i, line := range lines {
		line = bytes.TrimRight(line, "\r")
		lines[i] = line[bytes.LastIndexByte(line, '\r')+1:]
	}
	return bytes.Join(lines, []byte("\n"))
}
