package engine

import (
	"io"
	"runtime"
)

const maxFusedWorkers = 16

func fusedWorkerCount() int {
	if n := runtime.NumCPU(); n < maxFusedWorkers {
		return n
	}
	return maxFusedWorkers
}

func copyAvoidingFalseSharing[T any](shared []T) []T {
	return append([]T(nil), shared...)
}

func scanChunksInOrder(chunks lineChunks, scan func(chunk []byte) *fusedPartial, merge func(*fusedPartial) bool) error {
	if loaded, ok := chunks.(*loadedChunks); ok {
		return scanLoadedChunks(loaded, scan, merge)
	}
	workers := fusedWorkerCount()
	running := make(chan struct{}, workers)
	results := make(chan chan *fusedPartial, workers)
	reusable := make(chan []byte, 2*workers)
	stopped := make(chan struct{})
	var readErr error

	go func() {
		defer close(results)
		for {
			var buf []byte
			select {
			case <-stopped:
				return
			case buf = <-reusable:
			default:
			}
			chunk, err := chunks.next(buf)
			if err != nil {
				if err != io.EOF {
					readErr = err
				}
				return
			}
			result := make(chan *fusedPartial, 1)
			results <- result
			running <- struct{}{}
			go func() {
				result <- scan(chunk)
				select {
				case reusable <- chunk:
				default:
				}
				<-running
			}()
		}
	}()

	merging := true
	for result := range results {
		partial := <-result
		if merging && !merge(partial) {
			merging = false
			close(stopped)
		}
	}
	return readErr
}

func scanLoadedChunks(loaded *loadedChunks, scan func(chunk []byte) *fusedPartial, merge func(*fusedPartial) bool) error {
	spans := loaded.spans
	if len(spans) == 0 {
		return nil
	}
	if len(spans) == 1 {
		merge(scan(loaded.data[spans[0].Start:spans[0].End]))
		return nil
	}
	n := len(spans)
	partials := make([]*fusedPartial, n)
	ready := make([]chan struct{}, n)
	for i := 0; i < n; i++ {
		ready[i] = make(chan struct{})
	}
	for i := 0; i < n; i++ {
		span := spans[i]
		go func(idx int, chunk []byte) {
			partials[idx] = scan(chunk)
			close(ready[idx])
		}(i, loaded.data[span.Start:span.End])
	}
	merging := true
	for i := 0; i < n; i++ {
		<-ready[i]
		if merging && !merge(partials[i]) {
			merging = false
		}
	}
	return nil
}
