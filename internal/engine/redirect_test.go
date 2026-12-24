package engine

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

func TestRedirection_OutputCloseFails_ReturnsError(t *testing.T) {
	s, _, _ := newTestSession(t)
	target := syntax.LiteralWord(filepath.Join(t.TempDir(), "out.txt"))
	redirected, err := s.openRedirects(context.Background(), []syntax.Redirect{{Kind: syntax.RedirOut, Target: target}}, stdio{out: io.Discard, err: io.Discard}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := redirected.outputs[0].Close(); err != nil {
		t.Fatal(err)
	}
	if err := redirected.close(); err == nil {
		t.Fatal("expected the failed close to be reported")
	}
	if err := redirected.close(); err != nil {
		t.Fatalf("closing twice must be harmless, got %v", err)
	}
}

func TestOutcome_WithError_KeepsFirstFailure(t *testing.T) {
	got := outcome{code: 3}.withError(io.ErrShortWrite).withError(io.ErrUnexpectedEOF)
	if got.err != io.ErrShortWrite || got.code != 3 {
		t.Fatalf("got code=%d err=%v", got.code, got.err)
	}
	if got := (outcome{}).withError(io.ErrShortWrite); got.code != 1 {
		t.Fatalf("got code=%d, want 1", got.code)
	}
}
