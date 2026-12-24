package repl

import "strings"

type highlighter struct {
	operators     map[string]bool
	shellWords    map[string]bool
	commandExists func(name string) bool
	isUnitLiteral func(text string) bool
}

func newHighlighter(cfg Config) highlighter {
	return highlighter{
		operators:     nameSet(cfg.Operators),
		shellWords:    nameSet(cfg.Builtins, cfg.Keywords),
		commandExists: cfg.CommandExists,
		isUnitLiteral: cfg.IsUnitLiteral,
	}
}

func nameSet(lists ...[]string) map[string]bool {
	set := make(map[string]bool)
	for _, names := range lists {
		for _, name := range names {
			set[name] = true
		}
	}
	return set
}

type highlightToken int

const (
	blankToken highlightToken = iota
	symbolToken
	quotedToken
	wordToken
)

func (h highlighter) highlight(line string) string {
	var out strings.Builder
	atCommand := true
	for line != "" {
		kind, length := nextHighlightToken(line)
		text := line[:length]
		line = line[length:]
		switch {
		case kind == blankToken:
			out.WriteString(text)
			atCommand = atCommand || strings.Contains(text, "\n")
		case kind == symbolToken:
			out.WriteString(ansiBrightWhite + text + ansiReset)
			atCommand = atCommand || startsCommand(text)
		case kind == quotedToken:
			out.WriteString(ansiYellow + text + ansiReset)
			atCommand = false
		case atCommand && text == "!":
			out.WriteString(ansiBrightWhite + text + ansiReset)
		case atCommand:
			out.WriteString(h.commandColor(text) + text + ansiReset)
			atCommand = false
		default:
			out.WriteString(h.colorArgument(text))
		}
	}
	return out.String()
}

func (h highlighter) commandColor(name string) string {
	switch {
	case h.operators[name]:
		return ansiBoldMagenta
	case h.shellWords[name]:
		return ansiCyan
	case h.commandExists(name):
		return ansiGreen
	}
	return ansiRed
}

func (h highlighter) colorArgument(text string) string {
	switch {
	case len(text) > 1 && text[0] == '-':
		return ansiMagenta + text + ansiReset
	case len(text) > 1 && text[0] == '@':
		return ansiBrightYellow + text + ansiReset
	case h.isUnitLiteral(text):
		return ansiBrightCyan + text + ansiReset
	}
	return text
}

func nextHighlightToken(s string) (highlightToken, int) {
	if n := len(s) - len(strings.TrimLeft(s, " \t\n")); n > 0 {
		return blankToken, n
	}
	if n := symbolLength(s); n > 0 {
		return symbolToken, n
	}
	if s[0] == '\'' || s[0] == '"' {
		return quotedToken, quotedLength(s)
	}
	return wordToken, wordLength(s)
}

func wordLength(s string) int {
	n := 0
	for n < len(s) {
		switch {
		case s[n] == '\\' && n+1 < len(s):
			n += 2
		case n > 0 && (strings.ContainsRune(" \t\n'\"", rune(s[n])) || symbolLength(s[n:]) > 0):
			return n
		default:
			n++
		}
	}
	return n
}

func quotedLength(s string) int {
	quote := s[0]
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' && quote == '"' {
			i++
		} else if s[i] == quote {
			return i + 1
		}
	}
	return len(s)
}

func startsCommand(symbol string) bool {
	switch symbol {
	case "|", "&&", "||", ";", "&":
		return true
	}
	return false
}

var symbolsLongestFirst = []string{
	"2>&1", "1>&2",
	"<<<", "<<-", "2>>", "1>>", "&>>", ">&2",
	"&&", "||", ">>", "<<", "2>", "1>", "&>",
	"|", ";", ">", "<", "&",
}

func symbolLength(s string) int {
	for _, symbol := range symbolsLongestFirst {
		if strings.HasPrefix(s, symbol) {
			return len(symbol)
		}
	}
	return 0
}
