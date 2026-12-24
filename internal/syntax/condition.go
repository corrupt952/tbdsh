package syntax

import "strings"

func (p *parser) parseCondition(keyword string) (Condition, error) {
	p.lex.skipBlanks()
	var exprErr error
	if startsExpression(p.lex.src[p.lex.pos:]) {
		text, end, err := p.lex.conditionText()
		if err == nil {
			var expr Expr
			if expr, err = parseExprAt(text, p.lex.at()); err == nil {
				p.lex.cursor = end
				return Condition{Expr: expr}, nil
			}
		}
		exprErr = err
	}
	if tok := p.peek(); tok.kind == tokLBrace || tok.kind == tokEOF {
		return Condition{}, p.unexpected(tok, "missing condition in "+keyword+" statement")
	}
	p.inCondition = true
	command, err := p.parseList()
	p.inCondition = false
	if err != nil && exprErr != nil {
		err = exprErr
	}
	return Condition{Command: command}, err
}

func (c cursor) conditionText() (text string, end cursor, err error) {
	start := c.pos
	open := c.at()
	depth := 0
	for !c.eof() {
		switch b := c.peek(); {
		case b == '{' && depth == 0:
			return c.src[start:c.pos], c, nil
		case b == '"' || b == '\'':
			if _, err := c.readExpressionString(); err != nil {
				return "", c, err
			}
			continue
		case b == '$':
			if _, err := c.readExpansion(false); err != nil {
				return "", c, err
			}
			continue
		case b == '(':
			depth++
		case b == ')':
			depth--
		}
		c.advance()
	}
	if depth > 0 {
		return "", c, unterminated(open, "'(' in condition")
	}
	return c.src[start:], c, nil
}

func startsExpression(src string) bool {
	src = trimLeadingSpace(src)
	for strings.HasPrefix(src, "!") {
		src = trimLeadingSpace(src[1:])
	}
	if src == "" {
		return false
	}
	switch b := src[0]; {
	case isDigit(b) || b == '(' || b == '"' || b == '\'':
		return true
	case b == '$':
		rest := strings.TrimLeftFunc(src[1:], isNameRune)
		next := trimLeadingSpace(rest)
		return next == "" || strings.IndexByte("{)&|", next[0]) >= 0 || startsWithOperator(rest)
	case !isIdentStart(b):
		return false
	}
	rest := strings.TrimLeftFunc(src, isNameRune)
	switch name := src[:len(src)-len(rest)]; strings.ToLower(name) {
	case "true", "false", "null", "not":
		return rest == "" || rest[0] == '{' || isMetacharacter(rest[0])
	}
	return strings.HasPrefix(rest, "(") || startsWithOperator(rest)
}

func startsWithOperator(rest string) bool {
	src := trimLeadingSpace(rest)
	if src == "" {
		return false
	}
	spaced := len(src) < len(rest)
	next := byte(0)
	if len(src) > 1 {
		next = src[1]
	}
	switch b := src[0]; b {
	case '=', '!', '~':
		return next == '='
	case '<', '>':
		return next != b && next != '(' && next != '&'
	case '+', '*', '%':
		return !spaced || isSpace(next)
	case '-':
		return (spaced && isSpace(next)) || (!spaced && isDigit(next))
	case '/':
		return spaced && isSpace(next)
	}
	word := src[:len(src)-len(strings.TrimLeftFunc(src, isNameRune))]
	_, isOperator := wordOperators[strings.ToLower(word)]
	return spaced && isOperator
}

func trimLeadingSpace(s string) string {
	return strings.TrimLeft(s, " \t\r\n")
}

func isNameRune(r rune) bool {
	return r == '.' || (r < 0x80 && isIdentChar(byte(r)))
}
