package engine

import (
	"bytes"
	"io"
	"time"
)

type arrivals struct {
	chunks  chan []byte
	stopped chan struct{}
}

func newArrivals(r io.Reader) *arrivals {
	a := &arrivals{chunks: make(chan []byte, 16), stopped: make(chan struct{})}
	go a.read(r)
	return a
}

func (a *arrivals) read(r io.Reader) {
	defer close(a.chunks)
	for {
		chunk := make([]byte, arrivalBytes)
		n, err := r.Read(chunk)
		if n > 0 {
			select {
			case a.chunks <- chunk[:n]:
			case <-a.stopped:
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (a *arrivals) stop() {
	close(a.stopped)
}

func (a *arrivals) untilPause(accepts func(firstLine []byte) bool) (text []byte, complete bool) {
	pause := time.NewTimer(producerPause)
	defer pause.Stop()
	started := time.Now()
	var paused <-chan time.Time
	for {
		select {
		case chunk, open := <-a.chunks:
			if !open {
				return text, true
			}
			text = append(text, chunk...)
			if time.Since(started) < producerPatience {
				pause.Stop()
				pause = time.NewTimer(producerPause)
				paused = pause.C
				continue
			}
		case <-paused:
			paused = nil
		}
		line, found := firstFullLine(text)
		if !found {
			continue
		}
		if accepts(line) {
			return text, false
		}
		for chunk := range a.chunks {
			text = append(text, chunk...)
		}
		return text, true
	}
}

func firstFullLine(text []byte) (line []byte, found bool) {
	for {
		end := bytes.IndexByte(text, '\n')
		if end < 0 {
			return nil, false
		}
		if line = bytes.TrimSpace(text[:end]); len(line) > 0 {
			return line, true
		}
		text = text[end+1:]
	}
}

func (a *arrivals) next(text []byte) (more []byte, open bool) {
	chunk, open := <-a.chunks
	text = append(text, chunk...)
	for open && len(text) < maxBatchBytes {
		select {
		case chunk, open = <-a.chunks:
			text = append(text, chunk...)
		default:
			return text, true
		}
	}
	return text, open
}
