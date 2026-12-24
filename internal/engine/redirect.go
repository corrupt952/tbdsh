package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

type redirection struct {
	stdio
	hasOutput bool
	inputs    []*os.File
	outputs   []*os.File
}

func (r *redirection) close() error {
	for _, f := range r.inputs {
		_ = f.Close()
	}
	var firstErr error
	for _, f := range r.outputs {
		if err := f.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	r.inputs, r.outputs = nil, nil
	return firstErr
}

func (s *Session) openRedirects(ctx context.Context, redirects []syntax.Redirect, std stdio, procSub *procSubCleanup) (*redirection, error) {
	r := &redirection{stdio: std}
	for _, redirect := range redirects {
		if err := s.applyRedirect(ctx, r, redirect, procSub); err != nil {
			_ = r.close()
			return nil, err
		}
	}
	return r, nil
}

func (s *Session) applyRedirect(ctx context.Context, r *redirection, redirect syntax.Redirect, procSub *procSubCleanup) error {
	switch redirect.Kind {
	case syntax.RedirErrToOut:
		r.out = shareable(r.out)
		r.err = r.out
		return nil
	case syntax.RedirOutToErr:
		r.err = shareable(r.err)
		r.out = r.err
		r.hasOutput = true
		return nil
	}
	if output, ok := outputRedirects[redirect.Kind]; ok && s.isReadOnly() {
		return fmt.Errorf("sandbox --ro: %s redirection blocked in read-only scope", output.label)
	}
	target, err := s.expanding(ctx, r.err, procSub).text(redirect.Target)
	if err != nil {
		return err
	}
	switch redirect.Kind {
	case syntax.RedirHereDoc:
		r.in = strings.NewReader(target)
		return nil
	case syntax.RedirHereString:
		r.in = strings.NewReader(target + "\n")
		return nil
	case syntax.RedirIn:
		f, err := os.Open(s.resolvePath(target))
		if err != nil {
			return err
		}
		r.inputs = append(r.inputs, f)
		r.in = f
		return nil
	}
	return s.openOutput(r, outputRedirects[redirect.Kind], target)
}

type outputRedirect struct {
	label    string
	append   bool
	toStdout bool
	toStderr bool
}

var outputRedirects = map[syntax.RedirectKind]outputRedirect{
	syntax.RedirOut:       {label: "write", toStdout: true},
	syntax.RedirAppend:    {label: "write", toStdout: true, append: true},
	syntax.RedirErrOut:    {label: "stderr", toStderr: true},
	syntax.RedirErrAppend: {label: "stderr", toStderr: true, append: true},
	syntax.RedirAllOut:    {label: "write", toStdout: true, toStderr: true},
	syntax.RedirAllAppend: {label: "write", toStdout: true, toStderr: true, append: true},
}

func (s *Session) openOutput(r *redirection, output outputRedirect, target string) error {
	if !output.toStdout && !output.toStderr {
		return errors.New("unsupported redirection")
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if output.append {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(s.resolvePath(target), flags, 0o644)
	if err != nil {
		return err
	}
	r.outputs = append(r.outputs, f)
	if output.toStdout {
		r.out = f
		r.hasOutput = true
	}
	if output.toStderr {
		r.err = f
	}
	return nil
}
