package engine

import (
	"bytes"
	"context"
	"io"
	"os"
	"sync"
)

type stdio struct {
	in  io.Reader
	out io.Writer
	err io.Writer
}

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (sw *syncWriter) Write(p []byte) (int, error) {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	return sw.w.Write(p)
}

func (sw *syncWriter) hold() func() {
	return holdOutputs(sw.w)
}

func shareable(w io.Writer) io.Writer {
	switch w.(type) {
	case nil, *os.File, *syncWriter, *captureBuffer:
		return w
	}
	return &syncWriter{w: w}
}

func shareableOutputs(out, err io.Writer) (io.Writer, io.Writer) {
	shared := shareable(out)
	if err == out {
		return shared, shared
	}
	return shared, shareable(err)
}

type captureBuffer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	forward io.Writer
	holders int
	idle    chan struct{}
}

func (b *captureBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.forward != nil {
		return b.forward.Write(p)
	}
	return b.buf.Write(p)
}

func (b *captureBuffer) hold() func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.holders++
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.holders--
		if b.holders == 0 && b.idle != nil {
			close(b.idle)
			b.idle = nil
		}
	}
}

func (b *captureBuffer) finish(ctx context.Context) []byte {
	b.mu.Lock()
	var idle chan struct{}
	if b.holders > 0 {
		idle = make(chan struct{})
		b.idle = idle
	}
	b.mu.Unlock()
	if idle != nil {
		select {
		case <-idle:
		case <-ctx.Done():
		}
	}
	return b.take()
}

func (b *captureBuffer) take() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	data := b.buf.Bytes()
	b.buf = bytes.Buffer{}
	return data
}

func (b *captureBuffer) forwardTo(w io.Writer) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, _ = b.buf.WriteTo(w)
	b.forward = w
}

type heldOutput interface {
	hold() (release func())
}

func holdOutputs(writers ...io.Writer) (release func()) {
	var releases []func()
	for _, w := range writers {
		if held, ok := w.(heldOutput); ok {
			releases = append(releases, held.hold())
		}
	}
	return func() {
		for _, release := range releases {
			release()
		}
	}
}

func readInputBytes(args []string, stdin io.Reader, s *Session) ([]byte, error) {
	if len(args) > 0 {
		return os.ReadFile(s.resolvePath(args[0]))
	}
	if stdin == nil {
		return nil, nil
	}
	return io.ReadAll(stdin)
}
