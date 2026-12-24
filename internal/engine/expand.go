package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

type expander struct {
	ctx        context.Context
	session    *Session
	stderr     io.Writer
	procSub    *procSubCleanup
	cmdSubCode *int
}

func (s *Session) expanding(ctx context.Context, stderr io.Writer, procSub *procSubCleanup) expander {
	return expander{ctx: ctx, session: s, stderr: stderr, procSub: procSub}
}

func (e expander) text(w syntax.Word) (string, error) {
	if len(w.Parts) == 0 {
		return "", nil
	}
	if len(w.Parts) == 1 {
		return e.part(w, 0, w.Parts[0])
	}
	var out strings.Builder
	for i, part := range w.Parts {
		text, err := e.part(w, i, part)
		if err != nil {
			return "", err
		}
		out.WriteString(text)
	}
	return out.String(), nil
}

func (e expander) part(w syntax.Word, index int, part syntax.WordPart) (string, error) {
	switch part.Kind {
	case syntax.PartLiteral:
		if index == 0 && w.HasTilde {
			return e.session.expandTilde(part.Text), nil
		}
		return part.Text, nil
	case syntax.PartVar:
		value, _ := e.session.lookupScalarVar(part.Text)
		return value, nil
	case syntax.PartArith:
		n, err := evalArith(part.Text, e.variable, e.session.setVarInternal)
		return strconv.FormatInt(n, 10), err
	case syntax.PartParamExp:
		return e.parameter(part)
	case syntax.PartCmdSub:
		return e.commandOutput(part.Text), nil
	case syntax.PartProcSubIn:
		if e.procSub == nil {
			return "", fmt.Errorf("process substitution <(%s) is not supported in this context", part.Text)
		}
		return e.session.evalProcSubIn(e.ctx, part.Text, e.stderr, e.procSub)
	case syntax.PartProcSubOut:
		if e.procSub == nil {
			return "", fmt.Errorf("process substitution >(%s) is not supported in this context", part.Text)
		}
		return e.session.prepareProcSubOut(part.Text, e.procSub)
	}
	return "", fmt.Errorf("unsupported word part %d", part.Kind)
}

func (e expander) variable(name string) string {
	value, _ := e.session.lookupScalarVar(name)
	return value
}

func (e expander) parameter(part syntax.WordPart) (string, error) {
	var wordErr error
	expandWord := func(raw string) string {
		if !strings.ContainsAny(raw, `$'"`) {
			return raw
		}
		word, err := syntax.ParseText(raw, part.Quoted)
		if err == nil {
			raw, err = e.text(word)
		}
		if err != nil && wordErr == nil {
			wordErr = err
		}
		return raw
	}
	value, err := evalParamExp(part.Text, e.session.lookupScalarVar, e.session.setVarInternal, expandWord)
	if wordErr != nil {
		return "", wordErr
	}
	return value, err
}

func (e expander) commandOutput(src string) string {
	var out captureBuffer
	errOut := e.stderr
	if errOut == nil {
		errOut = io.Discard
	}
	sub := e.session.cmdSubSession()
	res := sub.evalScriptPrinting(e.ctx, src, stdio{in: bytes.NewReader(nil), out: &out, err: errOut})
	if sub.isInterrupted() {
		e.session.interruptScript()
	}
	if e.cmdSubCode != nil {
		code := res.code
		if requested, exitCode := sub.IsExitRequested(); requested {
			code = exitCode
		}
		*e.cmdSubCode = code
	}
	return strings.TrimRight(string(out.finish(e.ctx)), "\r\n")
}

func (e expander) fields(words []syntax.Word) ([]string, error) {
	out := make([]string, 0, len(words))
	var err error
	for _, w := range words {
		out, err = e.appendWord(out, w)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (e expander) appendWord(out []string, w syntax.Word) ([]string, error) {
	if !w.HasBraces {
		if len(w.Parts) == 1 {
			p := w.Parts[0]
			switch p.Kind {
			case syntax.PartLiteral:
				text := p.Text
				if w.HasTilde {
					text = e.session.expandTilde(text)
				}
				if !p.Quoted && strings.ContainsAny(text, globCharacters) {
					if matches := e.session.expandGlobPattern(text); len(matches) > 0 {
						return append(out, matches...), nil
					}
				}
				if p.Quoted || text != "" {
					out = append(out, text)
				}
				return out, nil
			case syntax.PartVar:
				if p.Text != "@" {
					text, _ := e.session.lookupScalarVar(p.Text)
					if p.Quoted || text != "" {
						out = append(out, text)
					}
					return out, nil
				}
			}
		}
		return e.appendExpandedWord(out, w)
	}
	alternatives, err := braceAlternatives(w)
	if err != nil {
		return nil, err
	}
	for _, alternative := range alternatives {
		out, err = e.appendExpandedWord(out, alternative)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (e expander) appendExpandedWord(out []string, w syntax.Word) ([]string, error) {
	fields, err := e.wordFields(w)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		if f.isGlob {
			if matches := e.session.expandGlobPattern(f.text); len(matches) > 0 {
				out = append(out, matches...)
				continue
			}
		}
		out = append(out, f.text)
	}
	return out, nil
}

func braceAlternatives(w syntax.Word) ([]syntax.Word, error) {
	var words []syntax.Word
	for _, src := range expandBraces(w.Raw) {
		word, err := syntax.ParseWord(src)
		if err != nil {
			return nil, err
		}
		words = append(words, word)
	}
	return words, nil
}

type field struct {
	text   string
	isGlob bool
}

type fieldBuilder struct {
	done    []field
	current field
	open    bool
}

func (b *fieldBuilder) add(text string, quoted bool) {
	b.current.text += text
	b.open = b.open || quoted || text != ""
}

func (b *fieldBuilder) split() {
	if b.open {
		b.done = append(b.done, b.current)
	}
	b.current, b.open = field{}, false
}

func (b *fieldBuilder) addSplitting(text string) {
	words := strings.FieldsFunc(text, isFieldSeparator)
	if text != "" && isFieldSeparator(rune(text[0])) {
		b.split()
	}
	for i, word := range words {
		if i > 0 {
			b.split()
		}
		b.add(word, false)
	}
	if text != "" && isFieldSeparator(rune(text[len(text)-1])) {
		b.split()
	}
}

func isFieldSeparator(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n'
}

func (b *fieldBuilder) addArgs(args []string, quoted bool) {
	first := true
	for _, arg := range args {
		if arg == "" && !quoted {
			continue
		}
		if !first {
			b.split()
		}
		first = false
		b.add(arg, quoted)
	}
}

func (e expander) wordFields(w syntax.Word) ([]field, error) {
	var b fieldBuilder
	for i, part := range w.Parts {
		if part.Kind == syntax.PartVar && part.Text == "@" {
			b.addArgs(e.session.positionalArgs(), part.Quoted)
			continue
		}
		text, err := e.part(w, i, part)
		if err != nil {
			return nil, err
		}
		if part.Kind == syntax.PartCmdSub && !part.Quoted {
			b.addSplitting(text)
			continue
		}
		if part.Kind == syntax.PartLiteral && !part.Quoted && strings.ContainsAny(text, globCharacters) {
			b.current.isGlob = true
		}
		b.add(text, part.Quoted)
	}
	b.split()
	return b.done, nil
}

func (e expander) assignments(assignments []syntax.Assignment) ([]syntax.Assignment, error) {
	if len(assignments) == 0 {
		return nil, nil
	}
	out := make([]syntax.Assignment, len(assignments))
	for i, a := range assignments {
		value, err := e.text(a.Value)
		if err != nil {
			return nil, err
		}
		out[i] = syntax.Assignment{Key: a.Key, Value: syntax.LiteralWord(value)}
	}
	return out, nil
}
