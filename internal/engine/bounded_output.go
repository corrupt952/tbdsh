package engine

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"sync"
)

type limitBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (l *limitBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := p
	if room := l.limit - l.buf.Len(); len(kept) > room {
		kept = kept[:room]
	}
	l.buf.Write(kept)
	return len(p), nil
}

func (l *limitBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *limitBuffer) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Len()
}

type outputStreams uint8

const (
	stdoutOnly outputStreams = iota
	stdoutAndStderr
)

func outputUntilDone(ctx context.Context, cmd *exec.Cmd, streams outputStreams, maxBytes int) (string, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return "", err
	}
	cmd.Stdout = writer
	if streams == stdoutAndStderr {
		cmd.Stderr = writer
	}
	err = cmd.Start()
	writer.Close()
	if err != nil {
		reader.Close()
		return "", err
	}

	out := &limitBuffer{limit: maxBytes}
	outputClosed := make(chan struct{})
	go func() {
		defer close(outputClosed)
		defer reader.Close()
		_, _ = io.Copy(out, reader)
	}()
	err = cmd.Wait()
	select {
	case <-outputClosed:
	case <-ctx.Done():
	}
	return out.String(), err
}
