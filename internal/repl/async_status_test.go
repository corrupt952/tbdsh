package repl

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestAsyncStatus_ResultWhileIdle_RedrawsWithoutInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("input polling is not available")
	}
	input, keyboard, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer keyboard.Close()
	ty := newTypist(t, 30, 5, Config{AsyncRightPromptFunc: func(context.Context) string { return "[async]" }})
	ty.editor.config.In = input
	ty.editor.keys = newKeyReader(input)

	type lineResult struct {
		line string
		err  error
	}
	finished := make(chan lineResult, 1)
	go func() {
		line, err := ty.editor.readLineInteractive()
		finished <- lineResult{line, err}
	}()

	shown := "> " + "                     " + "[async]"
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		ty.playOutput()
		if lines := ty.screen.lines(); len(lines) == 1 && lines[0] == shown {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status was not drawn: %q", ty.screen.lines())
		}
	}
	if _, err := keyboard.WriteString("hi\r"); err != nil {
		t.Fatal(err)
	}
	if got := <-finished; got.line != "hi" || got.err != nil {
		t.Fatalf("line = %q, %v, want hi", got.line, got.err)
	}
}

func TestAsyncStatus_LineSubmittedFirst_CancelsFetch(t *testing.T) {
	cancelled := make(chan struct{})
	ty := newTypist(t, 30, 5, Config{AsyncRightPromptFunc: func(ctx context.Context) string {
		<-ctx.Done()
		close(cancelled)
		return "[never]"
	}})
	ty.press("fast\r", nil)
	ty.expectLine("fast")
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("fetch was not cancelled")
	}
}

func TestAsyncStatus_FixedRightPrompt_IsJoined(t *testing.T) {
	ty := newTypist(t, 40, 5, Config{RightPromptFunc: func() string { return "12ms" }})
	s := ty.editor.newLineSession()
	defer s.close()
	for status, want := range map[string]string{"": "12ms", "*": "12ms *"} {
		s.status.text = status
		if got := s.rightPrompt(); got != want {
			t.Errorf("status %q: right prompt = %q, want %q", status, got, want)
		}
	}
}
