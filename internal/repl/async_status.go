package repl

import "context"

type asyncStatus struct {
	text   string
	result chan string
	cancel context.CancelFunc
}

func (a *asyncStatus) restart(fetch func(ctx context.Context) string) {
	a.stop()
	if fetch == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan string, 1)
	*a = asyncStatus{result: result, cancel: cancel}
	go func() {
		if text := fetch(ctx); ctx.Err() == nil {
			result <- text
		}
	}()
}

func (a *asyncStatus) stop() {
	if a.cancel != nil {
		a.cancel()
	}
	*a = asyncStatus{}
}

func (a *asyncStatus) poll() (changed bool) {
	select {
	case text := <-a.result:
		changed = text != a.text
		a.text = text
	default:
	}
	return changed
}
