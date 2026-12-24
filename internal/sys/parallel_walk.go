package sys

import (
	"context"
	"runtime"
	"sync"
)

func workerCount(n int) int {
	if n > 0 {
		return n
	}
	c := runtime.NumCPU()
	if c < 1 {
		return 1
	}
	if c > 16 {
		return 16
	}
	return c
}

const breadthFirstIsFaster = runtime.GOOS == "linux"

func parallelWalk[T any](ctx context.Context, workers int, root T, newVisitor func() func(T) []T) error {
	var (
		mu      sync.Mutex
		cond    = sync.NewCond(&mu)
		queue   = []T{root}
		pending = 1
		wg      sync.WaitGroup
	)

	take := func() (T, bool) {
		mu.Lock()
		defer mu.Unlock()
		for len(queue) == 0 && pending > 0 && ctx.Err() == nil {
			cond.Wait()
		}
		var task T
		if pending == 0 || ctx.Err() != nil {
			cond.Broadcast()
			return task, false
		}
		var none T
		if breadthFirstIsFaster {
			task, queue[0] = queue[0], none
			queue = queue[1:]
		} else {
			last := len(queue) - 1
			task, queue[last] = queue[last], none
			queue = queue[:last]
		}
		return task, true
	}

	finish := func(children []T) {
		mu.Lock()
		defer mu.Unlock()
		queue = append(queue, children...)
		pending += len(children) - 1
		if len(children) > 0 || pending == 0 || ctx.Err() != nil {
			cond.Broadcast()
		}
	}

	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			visit := newVisitor()
			for task, ok := take(); ok; task, ok = take() {
				finish(visit(task))
			}
		}()
	}
	wg.Wait()
	return ctx.Err()
}
