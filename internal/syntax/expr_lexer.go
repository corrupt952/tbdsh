package syntax

import (
	"fmt"
	"strings"
)

type exprTokenKind int

const (
	exprEOF exprTokenKind = iota
	exprIdent
	exprNumber
	exprString
	exprSymbol
)

type exprToken struct {
	kind exprTokenKind
	text string
	pos  Position
}

var exprSymbolsLongestFirst = []string{
	"==", "!=", "<=", ">=", "~=", "&&", "||",
	"(", ")", ",", "+", "-", "*", "/", "%", "!", "<", ">",
}

var halfTypedSymbols = map[byte]string{'=': "==", '~': "~=", '&': "&&", '|': "||"}

func tokenizeExpr(src string, base Position) ([]exprToken, error) {
	c := newCursor(src)
	c.line, c.col = base.Line, base.Col
	var tokens []exprToken
	for {
		tok, err := c.nextExprToken()
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
		if tok.kind == exprEOF {
			return tokens, nil
		}
	}
}

func (c *cursor) nextExprToken() (exprToken, error) {
	c.skipWhile(isSpace)
	tok := exprToken{pos: c.at()}
	if c.eof() {
		return tok, nil
	}
	start := c.pos
	switch b := c.peek(); {
	case b == '"' || b == '\'':
		text, err := c.readExpressionString()
		tok.kind, tok.text = exprString, text
		return tok, err
	case isDigit(b):
		c.skipNumberWithUnit()
		tok.kind = exprNumber
	case isIdentStart(b) || b == '$':
		c.advance()
		c.skipWhile(func(b byte) bool { return isIdentChar(b) || b == '.' })
		tok.kind = exprIdent
	default:
		symbol, err := c.exprSymbol()
		if err != nil {
			return tok, err
		}
		c.skip(len(symbol))
		tok.kind = exprSymbol
	}
	tok.text = c.src[start:c.pos]
	return tok, nil
}

func (c *cursor) exprSymbol() (string, error) {
	for _, symbol := range exprSymbolsLongestFirst {
		if c.hasPrefix(symbol) {
			return symbol, nil
		}
	}
	b := c.peek()
	if whole, ok := halfTypedSymbols[b]; ok {
		return "", &SyntaxError{Pos: c.at(), Msg: fmt.Sprintf("unexpected '%c', did you mean '%s'?", b, whole)}
	}
	return "", &SyntaxError{Pos: c.at(), Msg: fmt.Sprintf("unexpected character %q in expression", b)}
}

func (c *cursor) skipNumberWithUnit() {
	c.skipWhile(isDigit)
	if c.peek() == '.' {
		c.advance()
		c.skipWhile(isDigit)
	}
	for {
		switch {
		case isIdentStart(c.peek()) && c.peek() != '_':
			c.advance()
		case c.hasPrefix("\u00b5") || c.hasPrefix("\u03bc"):
			c.skip(2)
		default:
			return
		}
	}
}

var expressionStringEscapes = map[byte]byte{'n': '\n', 't': '\t', 'r': '\r', '\\': '\\', '"': '"'}

func (c *cursor) readExpressionString() (string, error) {
	if c.peek() == '\'' {
		return c.readSingleQuoted()
	}
	open := c.at()
	c.advance()
	var out strings.Builder
	for !c.eof() {
		b := c.advance()
		if b == '"' {
			return out.String(), nil
		}
		if b != '\\' || c.eof() {
			out.WriteByte(b)
			continue
		}
		escaped := c.advance()
		if plain, ok := expressionStringEscapes[escaped]; ok {
			out.WriteByte(plain)
		} else {
			out.WriteByte('\\')
			out.WriteByte(escaped)
		}
	}
	return "", unterminated(open, "string literal in expression")
}
