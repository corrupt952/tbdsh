package main

import (
	"sort"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

const redactedText = "<redacted>"

type textRange struct{ start, end int }

type redactor struct {
	src    string
	hidden []textRange
}

func redactSecrets(src string) string {
	r := &redactor{src: src}
	r.visitSource(src, 0)
	return r.text()
}

func (r *redactor) visitSource(src string, offset int) {
	program, err := syntax.Parse(src)
	if err != nil {
		if at := firstSecretCommand(src); at >= 0 {
			r.hide(offset+at, offset+len(src))
		}
		return
	}
	syntax.VisitPipelines(program.Stmts, func(pipeline *syntax.Pipeline) {
		for i, command := range pipeline.Commands {
			var producer *syntax.Command
			if i > 0 {
				producer = pipeline.Commands[i-1]
			}
			r.visitCommand(command, producer, offset)
		}
	})
}

func firstSecretCommand(src string) int {
	first := -1
	for _, name := range []string{"secret", "env-apply"} {
		if at := strings.Index(src, name); at >= 0 && (first < 0 || at < first) {
			first = at
		}
	}
	return first
}

func (r *redactor) visitCommand(command, producer *syntax.Command, offset int) {
	for _, word := range command.Args {
		r.visitNested(word, offset)
	}
	for _, assignment := range command.Env {
		r.visitNested(assignment.Value, offset)
	}
	if command.HasRawArgs() {
		r.visitBlock(command.RawArgs, command.Args[0], offset)
		return
	}
	names := literalTexts(command.Args)
	if len(names) == 0 {
		return
	}
	switch {
	case names[0] == "secret" && len(names) > 2 && names[1] == "set":
		r.hideValue(command, command.Args[3:], producer, offset)
	case names[0] == "env-apply":
		r.hideValue(command, command.Args[1+envApplyFlagCount(names[1:]):], producer, offset)
	case names[0] == "eval":
		inner := strings.Join(names[1:], " ")
		if redactSecrets(inner) != inner {
			r.hideWords(command.Args[1:], offset)
		}
	}
}

func (r *redactor) visitNested(word syntax.Word, offset int) {
	if strings.HasPrefix(word.Raw, "{") && strings.HasSuffix(word.Raw, "}") {
		r.visitSource(word.Raw[1:len(word.Raw)-1], offset+word.Pos.Offset+1)
		return
	}
	for _, part := range word.Parts {
		runsCommand := part.Kind == syntax.PartCmdSub || part.Kind == syntax.PartProcSubIn || part.Kind == syntax.PartProcSubOut
		if runsCommand && redactSecrets(part.Text) != part.Text {
			r.hideWords([]syntax.Word{word}, offset)
			return
		}
	}
}

func (r *redactor) visitBlock(rawArgs string, name syntax.Word, offset int) {
	open, end := strings.IndexByte(rawArgs, '{'), strings.LastIndexByte(rawArgs, '}')
	body := rawArgs
	if open >= 0 && end > open {
		body = rawArgs[open+1 : end]
	}
	afterName := offset + name.Pos.Offset + len(name.Raw)
	if at := strings.Index(r.src[afterName:], body); at >= 0 {
		r.visitSource(body, afterName+at)
	}
}

func (r *redactor) hideValue(command *syntax.Command, value []syntax.Word, producer *syntax.Command, offset int) {
	r.hideWords(value, offset)
	readsInput := len(value) == 0
	for _, redirect := range command.Redirects {
		if redirect.Kind == syntax.RedirHereDoc || redirect.Kind == syntax.RedirHereString {
			r.hideWords([]syntax.Word{redirect.Target}, offset)
		}
	}
	if readsInput && producer != nil && printsItsArguments(producer) {
		r.hideWords(producer.Args[1:], offset)
	}
}

func printsItsArguments(command *syntax.Command) bool {
	if len(command.Args) < 2 {
		return false
	}
	switch literalTexts(command.Args)[0] {
	case "echo", "print", "printf":
		return true
	}
	return false
}

func envApplyFlagCount(args []string) int {
	count := 0
	for count < len(args) {
		flag := args[count]
		name, format := flag, ""
		if eq := strings.IndexByte(flag, '='); eq > 0 {
			name, format = flag[:eq], flag[eq+1:]
		}
		switch {
		case flag == "--scoped" || flag == "-q" || flag == "--quiet" || flag == "--no-tx":
			count++
		case (flag == "-f" || flag == "--format") && count+1 < len(args) && isEnvApplyFormat(args[count+1]):
			count += 2
		case flag == "-f" || flag == "--format":
			return count + 1
		case (name == "-f" || name == "--format") && isEnvApplyFormat(format):
			count++
		default:
			return count
		}
	}
	return count
}

func isEnvApplyFormat(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "auto", "nu", "json":
		return true
	}
	return false
}

func literalTexts(words []syntax.Word) []string {
	texts := make([]string, len(words))
	for i, word := range words {
		for _, part := range word.Parts {
			texts[i] += part.Text
		}
	}
	return texts
}

func (r *redactor) hideWords(words []syntax.Word, offset int) {
	if len(words) == 0 {
		return
	}
	last := words[len(words)-1]
	r.hide(offset+words[0].Pos.Offset, offset+last.Pos.Offset+len(last.Raw))
}

func (r *redactor) hide(start, end int) {
	if start < end {
		r.hidden = append(r.hidden, textRange{start, end})
	}
}

func (r *redactor) text() string {
	sort.Slice(r.hidden, func(i, j int) bool { return r.hidden[i].start < r.hidden[j].start })
	var out strings.Builder
	shown := 0
	for _, hidden := range r.hidden {
		if hidden.start >= shown {
			out.WriteString(r.src[shown:hidden.start] + redactedText)
			if strings.HasSuffix(r.src[hidden.start:hidden.end], "\n") {
				out.WriteByte('\n')
			}
		}
		if hidden.end > shown {
			shown = hidden.end
		}
	}
	return out.String() + r.src[shown:]
}
