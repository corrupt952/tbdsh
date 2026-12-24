package syntax

import "strings"

type argLanguage int

const (
	expressionArgs argLanguage = iota + 1
	shellArgs
)

var rawArgCommands = map[string]argLanguage{
	"where":  expressionArgs,
	"derive": expressionArgs,
	"agg":    expressionArgs,
	"update": expressionArgs,
	"each":   shellArgs,
}

func (c *Command) HasRawArgs() bool {
	return len(c.Args) == 1 && rawArgCommands[c.Args[0].Raw] != 0
}

func (c *cursor) readRawArgs(language argLanguage, stopAtBrace bool) (string, error) {
	var out strings.Builder
	depth := 0
	openParen := c.at()
	for afterBlank := true; !c.eof(); {
		b := c.peek()
		if depth == 0 && (c.atRawArgsEnd(afterBlank) || (stopAtBrace && b == '{')) {
			break
		}
		if b == '#' && afterBlank {
			c.skipComment()
			continue
		}
		if c.skipLineContinuation() {
			continue
		}
		start := c.pos
		if language == expressionArgs && (b == '(' || b == ')') {
			if b == '(' && depth == 0 {
				openParen = c.at()
			}
			if b == '(' {
				depth++
			} else {
				depth--
			}
			c.advance()
		} else if err := c.skipRawUnit(language); err != nil {
			return "", err
		}
		out.WriteString(c.src[start:c.pos])
		afterBlank = isSpace(b)
	}
	if depth > 0 {
		return "", unterminated(openParen, "'('")
	}
	return strings.TrimSpace(out.String()), nil
}

func (c *cursor) atRawArgsEnd(afterBlank bool) bool {
	switch b := c.peek(); b {
	case '\n', ';', '|', '&', ')', '}':
		return true
	case '<':
		return c.peekAt(1) == '<'
	case '>':
		return c.peekAt(1) == '>' || c.peekAt(1) == '&'
	case '1', '2':
		return afterBlank && c.peekAt(1) == '>'
	}
	return false
}

func (c *cursor) skipRawUnit(language argLanguage) error {
	b := c.peek()
	open := c.at()
	c.endsWithBackslash = b == '\\' && c.pos+1 == len(c.src)
	switch {
	case language == expressionArgs && (b == '"' || b == '\''):
		_, err := c.readExpressionString()
		return err
	case language == expressionArgs:
		c.advance()
		return nil
	case b == '(':
		c.advance()
		_, err := c.readShellSource(')', open, "'('")
		return err
	case b == '{':
		c.advance()
		_, err := c.readShellSource('}', open, "'{' block")
		return err
	}
	return c.skipUnit(false)
}
