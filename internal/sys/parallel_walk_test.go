package sys

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fanOut(levels, width int) func(int) []int {
	return func(level int) []int {
		if level >= levels {
			return nil
		}
		children := make([]int, width)
		for i := range children {
			children[i] = level + 1
		}
		return children
	}
}

func walkWithin(t *testing.T, ctx context.Context, workers int, visit func(int) []int) error {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		result <- parallelWalk(ctx, workers, 0, func() func(int) []int { return visit })
	}()
	select {
	case err := <-result:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("parallelWalk did not return")
		return nil
	}
}

func TestParallelWalk_WideTree_VisitsEveryTask(t *testing.T) {
	for _, workers := range []int{1, 3, 16} {
		var visited int64
		next := fanOut(3, 40)
		err := walkWithin(t, context.Background(), workers, func(level int) []int {
			atomic.AddInt64(&visited, 1)
			return next(level)
		})
		if want := int64(1 + 40 + 40*40 + 40*40*40); err != nil || visited != want {
			t.Fatalf("workers=%d: visited=%d want=%d err=%v", workers, visited, want, err)
		}
	}
}

func TestParallelWalk_CanceledBeforeStart_VisitsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := walkWithin(t, ctx, 4, func(int) []int {
		t.Error("visit called after cancel")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestParallelWalk_CanceledWhileWorkersWait_Returns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := walkWithin(t, ctx, 8, func(int) []int {
		time.Sleep(20 * time.Millisecond)
		cancel()
		return []int{1, 1, 1}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestParallelWalk_CanceledMidWalk_StopsTakingTasks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const workers = 4
	var mu sync.Mutex
	visited := 0
	next := fanOut(20, 3)
	err := walkWithin(t, ctx, workers, func(level int) []int {
		mu.Lock()
		visited++
		if visited == 100 {
			cancel()
		}
		mu.Unlock()
		return next(level)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if visited > 100+workers {
		t.Fatalf("visited %d tasks, want at most %d after cancel", visited, 100+workers)
	}
}
