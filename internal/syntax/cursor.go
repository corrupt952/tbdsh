package syntax

import (
	"fmt"
	"strings"
)

type Position struct {
	Line   int
	Col    int
	Offset int
}

func (p Position) String() string {
	return fmt.Sprintf("line %d, col %d", p.Line, p.Col)
}

type SyntaxError struct {
	Pos        Position
	Msg        string
	Incomplete bool
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("%s: %s", e.Pos.String(), e.Msg)
}

func unterminated(pos Position, what string) error {
	return &SyntaxError{Pos: pos, Msg: "unterminated " + what, Incomplete: true}
}

type cursor struct {
	src               string
	pos               int
	line              int
	col               int
	openBlocks        int
	endsWithBackslash bool
}

func newCursor(src string) cursor {
	return cursor{src: src, line: 1, col: 1}
}

func (c *cursor) at() Position {
	return Position{Line: c.line, Col: c.col, Offset: c.pos}
}

func (c *cursor) eof() bool {
	return c.pos >= len(c.src)
}

func (c *cursor) peek() byte {
	return c.peekAt(0)
}

func (c *cursor) peekAt(offset int) byte {
	if c.pos+offset >= len(c.src) {
		return 0
	}
	return c.src[c.pos+offset]
}

func (c *cursor) hasPrefix(prefix string) bool {
	return strings.HasPrefix(c.src[c.pos:], prefix)
}

func (c *cursor) advance() byte {
	if c.eof() {
		return 0
	}
	b := c.src[c.pos]
	c.pos++
	if b == '\n' {
		c.line++
		c.col = 1
	} else {
		c.col++
	}
	return b
}

func (c *cursor) skip(n int) {
	for ; n > 0; n-- {
		c.advance()
	}
}

func (c *cursor) skipWhile(match func(byte) bool) {
	for !c.eof() && match(c.peek()) {
		c.advance()
	}
}

func (c *cursor) skipLineContinuation() bool {
	switch {
	case c.hasPrefix("\\\n"):
		c.skip(2)
	case c.hasPrefix("\\\r\n"):
		c.skip(3)
	default:
		return false
	}
	return true
}

func (c *cursor) skipBlanks() {
	for {
		c.skipWhile(isBlank)
		if !c.skipLineContinuation() {
			return
		}
	}
}

func (c *cursor) skipComment() {
	c.skipWhile(func(b byte) bool { return b != '\n' })
}

func isBlank(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r'
}

func isSpace(b byte) bool {
	return isBlank(b) || b == '\n'
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentChar(b byte) bool {
	return isIdentStart(b) || isDigit(b)
}

func isIdentifier(s string) bool {
	if s == "" || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentChar(s[i]) {
			return false
		}
	}
	return true
}
