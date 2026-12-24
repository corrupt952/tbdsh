//go:build unix

package engine

import (
	"bytes"
	"io"
	"os"
	"strings"
	"sync"
)

type childStreams struct {
	stdio
	childEnds []*os.File
	copies    sync.WaitGroup
}

func openChildStreams(std stdio) (*childStreams, error) {
	c := &childStreams{stdio: std}
	if err := c.connectInput(); err != nil {
		return nil, err
	}
	var err error
	if c.out, err = c.connectOutput(std.out); err != nil {
		c.closeChildEnds()
		return nil, err
	}
	if std.err == std.out {
		c.err = c.out
		return c, nil
	}
	if c.err, err = c.connectOutput(std.err); err != nil {
		c.closeChildEnds()
		return nil, err
	}
	return c, nil
}

func (c *childStreams) connectInput() error {
	source := c.in
	if _, isFile := source.(*os.File); source == nil || isFile {
		return nil
	}
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	c.in = read
	c.childEnds = append(c.childEnds, read)
	done := func() {}
	if readsWithoutBlocking(source) {
		c.copies.Add(1)
		done = c.copies.Done
	}
	go func() {
		defer done()
		_, _ = io.Copy(write, source)
		_ = write.Close()
	}()
	return nil
}

func readsWithoutBlocking(r io.Reader) bool {
	switch r.(type) {
	case *bytes.Reader, *bytes.Buffer, *strings.Reader:
		return true
	}
	return false
}

func (c *childStreams) connectOutput(sink io.Writer) (io.Writer, error) {
	if _, isFile := sink.(*os.File); sink == nil || isFile {
		return sink, nil
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c.childEnds = append(c.childEnds, write)
	c.copies.Add(1)
	go func() {
		defer c.copies.Done()
		_, _ = io.Copy(sink, read)
		_ = read.Close()
	}()
	return write, nil
}

func (c *childStreams) closeChildEnds() {
	closeFiles(c.childEnds...)
	c.childEnds = nil
}

func closeFiles(files ...*os.File) {
	for _, f := range files {
		if f != nil {
			_ = f.Close()
		}
	}
}
