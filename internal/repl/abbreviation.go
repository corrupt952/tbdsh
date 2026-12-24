package repl

import "unicode"

func (b lineBuffer) withAbbreviationExpanded(lookup func(word string) (string, bool)) (lineBuffer, bool) {
	if !b.atEnd() && !endsWord(b.runes[b.cursor]) {
		return b, false
	}
	start, ok := commandWordStart(b.runes[:b.cursor])
	if !ok {
		return b, false
	}
	expansion, ok := lookup(string(b.runes[start:b.cursor]))
	if !ok {
		return b, false
	}
	b.replace(start, b.cursor, []rune(expansion))
	return b, true
}

func endsWord(r rune) bool {
	return unicode.IsSpace(r) || r == '|' || r == ';' || r == '&'
}

func commandWordStart(runes []rune) (start int, ok bool) {
	atCommand := true
	for i := 0; i < len(runes); {
		if unicode.IsSpace(runes[i]) {
			atCommand = atCommand || runes[i] == '\n'
			i++
			continue
		}
		if n := commandSeparatorLength(runes, i); n > 0 {
			i += n
			atCommand = true
			continue
		}
		end, plain := shellWordEnd(runes, i)
		if end == len(runes) {
			return i, plain && atCommand
		}
		i = end
		atCommand = false
	}
	return 0, false
}

func commandSeparatorLength(runes []rune, at int) int {
	r := runes[at]
	var next, previous rune
	if at+1 < len(runes) {
		next = runes[at+1]
	}
	if at > 0 {
		previous = runes[at-1]
	}
	switch {
	case (r == '|' || r == '&') && next == r:
		return 2
	case r == '|' || r == ';':
		return 1
	case r == '&' && previous != '>' && previous != '<' && next != '>':
		return 1
	}
	return 0
}

func shellWordEnd(runes []rune, start int) (end int, plain bool) {
	plain = true
	quote := rune(0)
	for i := start; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\\' && quote != '\'':
			plain = false
			i++
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			plain = false
			quote = r
		case unicode.IsSpace(r) || commandSeparatorLength(runes, i) > 0:
			return i, plain
		}
	}
	return len(runes), plain
}
