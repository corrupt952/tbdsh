package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxProcSubBytes = 64 << 20

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		return 0, errProcSubTooLarge(int64(b.max))
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) Bytes() []byte {
	return b.buf.Bytes()
}

type limitedWriter struct {
	w       io.Writer
	written int64
	max     int64
}

func (lw *limitedWriter) Write(p []byte) (int, error) {
	if lw.written+int64(len(p)) > lw.max {
		return 0, errProcSubTooLarge(lw.max)
	}
	n, err := lw.w.Write(p)
	lw.written += int64(n)
	return n, err
}

func errProcSubTooLarge(max int64) error {
	return fmt.Errorf("process substitution output exceeded %d bytes", max)
}

type procSubOut struct {
	path string
	cmd  string
}

type procSubCleanup struct {
	dirs []string
	outs []procSubOut
}

func (c *procSubCleanup) removeAll() {
	for _, dir := range c.dirs {
		_ = os.RemoveAll(dir)
	}
	c.dirs, c.outs = nil, nil
}

func (c *procSubCleanup) runConsumers(ctx context.Context, s *Session, stdout, stderr io.Writer) error {
	var firstErr error
	for _, out := range c.outs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.runProcSubConsumer(ctx, out, stdout, stderr); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *Session) runProcSubConsumer(ctx context.Context, out procSubOut, stdout, stderr io.Writer) error {
	f, err := os.Open(out.path)
	if err != nil {
		return fmt.Errorf("process substitution >(%s): %w", out.cmd, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("process substitution >(%s): %w", out.cmd, err)
	}
	if info.Size() > maxProcSubBytes {
		return fmt.Errorf("process substitution >(%s): output exceeded %d bytes", out.cmd, maxProcSubBytes)
	}
	std := stdio{in: f, out: stdout, err: stderr}
	res := s.subshell(std).evalScriptPrinting(ctx, out.cmd, std)
	if res.err == nil && res.code != 0 {
		return fmt.Errorf("process substitution >(%s) exited with status %d", out.cmd, res.code)
	}
	return res.err
}

func (c *procSubCleanup) createFile(name string) (*os.File, error) {
	dir, err := os.MkdirTemp("", "tbdsh-procsub-*")
	if err != nil {
		return nil, err
	}
	c.dirs = append(c.dirs, dir)
	return os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
}

func (s *Session) evalProcSubIn(ctx context.Context, src string, stderr io.Writer, cleanup *procSubCleanup) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.isReadOnly() {
		return "", errors.New("sandbox --ro: process substitution disabled in read-only mode")
	}
	f, err := cleanup.createFile("in")
	if err != nil {
		return "", fmt.Errorf("process substitution <(%s): %w", src, err)
	}
	std := stdio{in: bytes.NewReader(nil), out: &limitedWriter{w: f, max: maxProcSubBytes}, err: stderr}
	res := s.subshell(std).evalScriptPrinting(ctx, src, std)
	if err := f.Close(); err != nil && res.err == nil {
		res.err = err
	}
	if res.err != nil {
		return "", fmt.Errorf("process substitution <(%s): %w", src, res.err)
	}
	return f.Name(), nil
}

func (s *Session) prepareProcSubOut(src string, cleanup *procSubCleanup) (string, error) {
	if s.isReadOnly() {
		return "", errors.New("sandbox --ro: process substitution disabled in read-only mode")
	}
	f, err := cleanup.createFile("out")
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		return "", fmt.Errorf("process substitution >(%s): %w", src, err)
	}
	cleanup.outs = append(cleanup.outs, procSubOut{path: f.Name(), cmd: src})
	return f.Name(), nil
}
