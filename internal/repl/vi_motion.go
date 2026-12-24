package repl

import "unicode"

func isViWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func isViPunctuation(r rune) bool {
	return !unicode.IsSpace(r) && !isViWordRune(r)
}

func skipRunes(runes []rune, from int, class func(rune) bool) int {
	for from < len(runes) && class(runes[from]) {
		from++
	}
	return from
}

func skipRunesBack(runes []rune, from int, class func(rune) bool) int {
	for from > 0 && class(runes[from-1]) {
		from--
	}
	return from
}

func viRunEnd(runes []rune, from int) int {
	if from < len(runes) && isViWordRune(runes[from]) {
		return skipRunes(runes, from, isViWordRune)
	}
	return skipRunes(runes, from, isViPunctuation)
}

func viNextWordStart(runes []rune, cursor int) int {
	return skipRunes(runes, viRunEnd(runes, cursor), unicode.IsSpace)
}

func viChangeWordEnd(runes []rune, cursor int) int {
	if cursor < len(runes) && unicode.IsSpace(runes[cursor]) {
		return skipRunes(runes, cursor, unicode.IsSpace)
	}
	return viRunEnd(runes, cursor)
}

func viPreviousWordStart(runes []rune, cursor int) int {
	end := skipRunesBack(runes, cursor, unicode.IsSpace)
	if end > 0 && isViWordRune(runes[end-1]) {
		return skipRunesBack(runes, end, isViWordRune)
	}
	return skipRunesBack(runes, end, isViPunctuation)
}

func viWordEnd(runes []rune, cursor int) int {
	return viRunEnd(runes, skipRunes(runes, cursor+1, unicode.IsSpace)) - 1
}

func viFirstNonSpace(runes []rune) int {
	first := skipRunes(runes, 0, unicode.IsSpace)
	if first == len(runes) {
		return 0
	}
	return first
}

func viFindRune(runes []rune, cursor int, motion, target rune) (destination int, found bool) {
	step := 1
	if motion == 'F' || motion == 'T' {
		step = -1
	}
	for i := cursor + step; i >= 0 && i < len(runes); i += step {
		if runes[i] != target {
			continue
		}
		if motion == 't' || motion == 'T' {
			return i - step, true
		}
		return i, true
	}
	return 0, false
}

func viDestination(line lineBuffer, motion rune) (destination int, ok bool) {
	switch motion {
	case 'h':
		return line.cursor - 1, true
	case 'l':
		return line.cursor + 1, true
	case 'w':
		return viNextWordStart(line.runes, line.cursor), true
	case 'b':
		return viPreviousWordStart(line.runes, line.cursor), true
	case 'e':
		return viWordEnd(line.runes, line.cursor), true
	case '0':
		return 0, true
	case '^':
		return viFirstNonSpace(line.runes), true
	case '$':
		return len(line.runes), true
	}
	return 0, false
}
