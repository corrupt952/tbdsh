package engine

import (
	"bytes"
	"errors"
	"io"
	"os"

	"github.com/corrupt952/tbdsh/internal/formats"
)

type streamLimits struct {
	loadedFileBytes int64
	chunkBytes      int
}

var defaultStreamLimits = streamLimits{loadedFileBytes: 16 << 20, chunkBytes: 4 << 20}

const (
	minStreamChunkBytes = 1 << 10
	chunksPerWorker     = 4
	minLoadedChunkBytes = 128 << 10
	maxHeadBytes        = 256 << 10
	maxStreamLineBytes  = 64 << 20
	maxIdleReads        = 16
)

var (
	errNotRegularFile    = errors.New("not a regular file")
	errStreamLineTooLong = errors.New("line exceeds the streaming limit")
)

type lineChunks interface {
	next(buf []byte) ([]byte, error)
}

type fusedInput interface {
	head() ([]byte, error)
	chunksFrom(offset int) (lineChunks, error)
	close()
}

func openFusedInput(path string, limits streamLimits) (fusedInput, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegularFile
	}
	if info.Size() > limits.loadedFileBytes {
		f, err := os.Open(path)
		return &streamedFile{file: f, chunkBytes: limits.chunkBytesFor(info.Size())}, err
	}
	data, err := os.ReadFile(path)
	return loadedFile{data: data}, err
}

type loadedFile struct {
	data []byte
}

func (f loadedFile) head() ([]byte, error) {
	if len(f.data) <= maxHeadBytes {
		return f.data, nil
	}
	if nl := bytes.LastIndexByte(f.data[:maxHeadBytes], '\n'); nl >= 0 {
		return f.data[:nl+1], nil
	}
	return f.data, nil
}

func (f loadedFile) chunksFrom(offset int) (lineChunks, error) {
	count := 1 + len(f.data)/minLoadedChunkBytes
	if workers := fusedWorkerCount(); count > workers {
		count = workers
	}
	return &loadedChunks{data: f.data, spans: formats.SplitNewlineChunks(f.data, offset, count)}, nil
}

func (loadedFile) close() {}

type loadedChunks struct {
	data  []byte
	spans []formats.Chunk
}

func (c *loadedChunks) next([]byte) ([]byte, error) {
	if len(c.spans) == 0 {
		return nil, io.EOF
	}
	span := c.spans[0]
	c.spans = c.spans[1:]
	return c.data[span.Start:span.End], nil
}

type streamedFile struct {
	file       *os.File
	chunkBytes int
}

func (l streamLimits) chunkBytesFor(fileBytes int64) int {
	size := l.chunkBytes
	if share := fileBytes / int64(chunksPerWorker*fusedWorkerCount()); share < int64(size) {
		size = int(share)
	}
	if size < minStreamChunkBytes {
		return minStreamChunkBytes
	}
	return size
}

func (f *streamedFile) head() ([]byte, error) {
	size := f.chunkBytes
	if size > maxHeadBytes {
		size = maxHeadBytes
	}
	return (&streamedChunks{reader: f.file, size: size}).next(nil)
}

func (f *streamedFile) chunksFrom(offset int) (lineChunks, error) {
	if _, err := f.file.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, err
	}
	return &streamedChunks{reader: f.file, size: f.chunkBytes}, nil
}

func (f *streamedFile) close() { f.file.Close() }

type streamedChunks struct {
	reader io.Reader
	size   int
	carry  []byte
	ended  bool
}

func (c *streamedChunks) next(buf []byte) ([]byte, error) {
	if cap(buf) < c.size {
		buf = make([]byte, 0, c.size)
	}
	buf = append(buf[:0], c.carry...)
	c.carry = c.carry[:0]
	for !c.ended {
		if len(buf) == cap(buf) {
			if len(buf) >= maxStreamLineBytes {
				return nil, errStreamLineTooLong
			}
			buf = append(make([]byte, 0, 2*cap(buf)), buf...)
		}
		filled := len(buf)
		n, err := c.fill(buf[filled:cap(buf)])
		buf = buf[:filled+n]
		if err == io.EOF {
			c.ended = true
			break
		}
		if err != nil {
			return nil, err
		}
		if nl := bytes.LastIndexByte(buf[filled:], '\n'); nl >= 0 {
			end := filled + nl + 1
			c.carry = append(c.carry, buf[end:]...)
			return buf[:end], nil
		}
	}
	if len(buf) == 0 {
		return nil, io.EOF
	}
	return buf, nil
}

func (c *streamedChunks) fill(buf []byte) (int, error) {
	filled := 0
	for idle := 0; filled < len(buf); idle++ {
		n, err := c.reader.Read(buf[filled:])
		filled += n
		if err != nil {
			return filled, err
		}
		if n > 0 {
			idle = 0
		} else if idle == maxIdleReads {
			return filled, io.ErrNoProgress
		}
	}
	return filled, nil
}
