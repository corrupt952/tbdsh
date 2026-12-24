package syntax

import "strings"

var doubleQuoteEscapes = map[byte]byte{'"': '"', '\\': '\\', '$': '$', '`': '`', 'n': '\n', 't': '\t'}

var hereDocEscapes = map[byte]byte{'\\': '\\', '$': '$', '`': '`'}

func (c *cursor) readSingleQuoted() (string, error) {
	open := c.at()
	c.advance()
	start := c.pos
	c.skipWhile(func(b byte) bool { return b != '\'' })
	if c.eof() {
		return "", unterminated(open, "single-quoted string")
	}
	text := c.src[start:c.pos]
	c.advance()
	return text, nil
}

func (c *cursor) readDoubleQuoted() ([]WordPart, error) {
	open := c.at()
	c.advance()
	parts, closed, err := c.readInterpolated('"', doubleQuoteEscapes)
	if err != nil {
		return nil, err
	}
	if !closed {
		return nil, unterminated(open, "double-quoted string")
	}
	if len(parts) == 0 {
		parts = []WordPart{{Kind: PartLiteral, Quoted: true}}
	}
	return parts, nil
}

func (c *cursor) readInterpolated(closing byte, escapes map[byte]byte) (parts []WordPart, closed bool, err error) {
	var literal strings.Builder
	flush := func() {
		if literal.Len() > 0 {
			parts = append(parts, WordPart{Kind: PartLiteral, Text: literal.String(), Quoted: true})
			literal.Reset()
		}
	}
	for !c.eof() {
		switch b := c.peek(); {
		case closing != 0 && b == closing:
			c.advance()
			flush()
			return parts, true, nil
		case b == '\\' && c.pos+1 < len(c.src):
			c.advance()
			next := c.advance()
			if plain, ok := escapes[next]; ok {
				literal.WriteByte(plain)
			} else {
				literal.WriteByte('\\')
				literal.WriteByte(next)
			}
		case b == '$':
			flush()
			part, err := c.readExpansion(true)
			if err != nil {
				return nil, false, err
			}
			parts = append(parts, part)
		default:
			literal.WriteByte(c.advance())
		}
	}
	flush()
	return parts, false, nil
}

var ansiCEscapes = map[byte]byte{
	'n': '\n', 't': '\t', 'r': '\r', 'a': '\a', 'b': '\b', 'f': '\f', 'v': '\v',
	'\\': '\\', '\'': '\'', '"': '"', 'e': 0x1b, 'E': 0x1b,
}

func (c *cursor) readAnsiCQuoted() (string, error) {
	open := c.at()
	c.skip(2)
	var out strings.Builder
	for !c.eof() {
		b := c.advance()
		if b == '\'' {
			return out.String(), nil
		}
		if b != '\\' || c.eof() {
			out.WriteByte(b)
			continue
		}
		c.readAnsiCEscape(&out)
	}
	return "", unterminated(open, "ANSI-C quoted string $'...'")
}

func (c *cursor) readAnsiCEscape(out *strings.Builder) {
	b := c.advance()
	if plain, ok := ansiCEscapes[b]; ok {
		out.WriteByte(plain)
		return
	}
	switch {
	case b == 'x':
		if value, digits := c.readDigits(16, 2); digits > 0 {
			out.WriteByte(byte(value))
			return
		}
	case b == 'u':
		start := c.pos
		value, digits := c.readDigits(16, 4)
		if digits == 4 {
			out.WriteRune(rune(value))
			return
		}
		out.WriteString(`\u` + c.src[start:c.pos])
		return
	case digitValue(b) < 8:
		value, digits := c.readDigits(8, 2)
		first := digitValue(b)
		for ; digits > 0; digits-- {
			first *= 8
		}
		out.WriteByte(byte(first + value))
		return
	}
	out.WriteByte('\\')
	out.WriteByte(b)
}

func (c *cursor) readDigits(base, limit int) (value, digits int) {
	for digits < limit && !c.eof() && digitValue(c.peek()) < base {
		value = value*base + digitValue(c.advance())
		digits++
	}
	return value, digits
}

const notADigit = 255

func digitValue(b byte) int {
	switch {
	case isDigit(b):
		return int(b - '0')
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	default:
		return notADigit
	}
}

func (c *cursor) readExpansion(quoted bool) (WordPart, error) {
	open := c.at()
	c.advance()
	switch b := c.peek(); {
	case c.hasPrefix("(("):
		c.skip(2)
		text, err := c.readArithmetic(open)
		return WordPart{Kind: PartArith, Text: text, Quoted: quoted}, err
	case b == '(':
		c.advance()
		text, err := c.readShellSource(')', open, "command substitution $(")
		return WordPart{Kind: PartCmdSub, Text: text, Quoted: quoted}, err
	case b == '{':
		c.advance()
		return c.readBracedParameter(quoted, open)
	case isSpecialParameter(b):
		c.advance()
		return WordPart{Kind: PartVar, Text: string(rune(b)), Quoted: quoted}, nil
	case isIdentStart(b):
		start := c.pos
		c.skipWhile(isIdentChar)
		return WordPart{Kind: PartVar, Text: c.src[start:c.pos], Quoted: quoted}, nil
	}
	return WordPart{Kind: PartLiteral, Text: "$", Quoted: quoted}, nil
}

func isSpecialParameter(b byte) bool {
	return isDigit(b) || strings.IndexByte("?!$@#*", b) >= 0
}

func (c *cursor) readBracedParameter(quoted bool, open Position) (WordPart, error) {
	start := c.pos
	for depth := 1; !c.eof(); {
		switch c.peek() {
		case '{':
			depth++
			c.advance()
		case '}':
			depth--
			c.advance()
			if depth == 0 {
				return bracedParameterPart(c.src[start:c.pos-1], quoted, open)
			}
		default:
			if err := c.skipUnit(quoted); err != nil {
				return WordPart{}, err
			}
		}
	}
	return WordPart{}, unterminated(open, "${...} expansion")
}

func bracedParameterPart(inner string, quoted bool, open Position) (WordPart, error) {
	if inner == "" {
		return WordPart{}, &SyntaxError{Pos: open, Msg: "empty variable name in ${}"}
	}
	kind := PartParamExp
	if isIdentifier(inner) || (len(inner) == 1 && isSpecialParameter(inner[0])) {
		kind = PartVar
	}
	return WordPart{Kind: kind, Text: inner, Quoted: quoted}, nil
}

func (c *cursor) readArithmetic(open Position) (string, error) {
	start := c.pos
	for depth := 0; !c.eof(); {
		switch b := c.peek(); {
		case b == '(':
			depth++
			c.advance()
		case b == ')' && depth > 0:
			depth--
			c.advance()
		case c.hasPrefix("))"):
			c.skip(2)
			return c.src[start : c.pos-2], nil
		default:
			if err := c.skipUnit(false); err != nil {
				return "", err
			}
		}
	}
	return "", unterminated(open, "arithmetic expansion $((")
}

func (c *cursor) readShellSource(closing byte, open Position, what string) (string, error) {
	start := c.pos
	var docs []hereDoc
	for atWordStart := true; !c.eof(); {
		b := c.peek()
		switch {
		case b == closing:
			c.advance()
			return c.src[start : c.pos-1], nil
		case b == '#' && atWordStart:
			c.skipComment()
		case b == '\n':
			c.advance()
			for _, doc := range docs {
				if _, err := c.readHereDocBody(doc); err != nil {
					return "", err
				}
			}
			docs = nil
		case b == '(':
			nested := c.at()
			c.advance()
			if _, err := c.readShellSource(')', nested, "'('"); err != nil {
				return "", err
			}
		case b == '{' && closing == '}':
			nested := c.at()
			c.advance()
			if _, err := c.readShellSource('}', nested, "'{' block"); err != nil {
				return "", err
			}
		case c.hasPrefix("<<<"):
			c.skip(3)
		case c.hasPrefix("<<"):
			doc, err := c.readHereDocStart()
			if err != nil {
				return "", err
			}
			docs = append(docs, doc)
		default:
			if err := c.skipUnit(false); err != nil {
				return "", err
			}
		}
		atWordStart = isSpace(b) || strings.IndexByte(";|&({", b) >= 0
	}
	return "", unterminated(open, what)
}

func (c *cursor) skipUnit(insideDoubleQuotes bool) (err error) {
	switch b := c.peek(); {
	case b == '\\':
		c.skip(2)
	case b == '"':
		_, err = c.readDoubleQuoted()
	case b == '\'' && !insideDoubleQuotes:
		_, err = c.readSingleQuoted()
	case c.hasPrefix("$'") && !insideDoubleQuotes:
		_, err = c.readAnsiCQuoted()
	case b == '$':
		_, err = c.readExpansion(insideDoubleQuotes)
	default:
		c.advance()
	}
	return err
}

func SkipQuotedOrExpansion(src string, start int) int {
	switch src[start] {
	case '\\', '"', '\'', '$':
	default:
		return start
	}
	c := newCursor(src)
	c.pos = start
	if err := c.skipUnit(false); err != nil {
		return len(src)
	}
	return c.pos
}
