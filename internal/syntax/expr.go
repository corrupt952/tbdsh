package syntax

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	precedenceLowest = iota
	precedenceOr
	precedenceAnd
	precedenceNot
	precedenceComparison
	precedenceSum
	precedenceProduct
	precedencePrefix
)

type infixOperator struct {
	name       string
	precedence int
}

var symbolOperators = map[string]infixOperator{
	"||": {"or", precedenceOr},
	"&&": {"and", precedenceAnd},
	"==": {"==", precedenceComparison},
	"!=": {"!=", precedenceComparison},
	"<":  {"<", precedenceComparison},
	"<=": {"<=", precedenceComparison},
	">":  {">", precedenceComparison},
	">=": {">=", precedenceComparison},
	"~=": {"~=", precedenceComparison},
	"+":  {"+", precedenceSum},
	"-":  {"-", precedenceSum},
	"*":  {"*", precedenceProduct},
	"/":  {"/", precedenceProduct},
	"%":  {"%", precedenceProduct},
}

var wordOperators = map[string]infixOperator{
	"or":         {"or", precedenceOr},
	"and":        {"and", precedenceAnd},
	"contains":   {"contains", precedenceComparison},
	"startswith": {"startswith", precedenceComparison},
	"endswith":   {"endswith", precedenceComparison},
	"is":         {"is", precedenceComparison},
}

func ParseExpr(src string) (Expr, error) {
	return parseExprAt(src, Position{Line: 1, Col: 1})
}

func parseExprAt(src string, base Position) (Expr, error) {
	tokens, err := tokenizeExpr(src, base)
	if err != nil {
		return nil, err
	}
	p := &exprParser{tokens: tokens}
	if first := p.peek(); first.kind == exprEOF {
		return nil, &SyntaxError{Pos: first.pos, Msg: "empty expression"}
	}
	expr, err := p.parse(precedenceLowest)
	if err != nil {
		return nil, err
	}
	if rest := p.peek(); rest.kind != exprEOF {
		return nil, unexpectedInExpression(rest)
	}
	return expr, nil
}

func unexpectedInExpression(tok exprToken) error {
	return &SyntaxError{Pos: tok.pos, Msg: fmt.Sprintf("unexpected token %q in expression", tok.text)}
}

type exprParser struct {
	tokens []exprToken
	pos    int
}

func (p *exprParser) peek() exprToken {
	return p.tokens[p.pos]
}

func (p *exprParser) next() exprToken {
	tok := p.tokens[p.pos]
	if tok.kind != exprEOF {
		p.pos++
	}
	return tok
}

func (p *exprParser) takeSymbol(symbol string) bool {
	if tok := p.peek(); tok.kind != exprSymbol || tok.text != symbol {
		return false
	}
	p.next()
	return true
}

func (p *exprParser) takeWord(word string) bool {
	if tok := p.peek(); tok.kind != exprIdent || !strings.EqualFold(tok.text, word) {
		return false
	}
	p.next()
	return true
}

func infixOperatorOf(tok exprToken) (infixOperator, bool) {
	switch tok.kind {
	case exprSymbol:
		op, ok := symbolOperators[tok.text]
		return op, ok
	case exprIdent:
		op, ok := wordOperators[strings.ToLower(tok.text)]
		return op, ok
	}
	return infixOperator{}, false
}

func (p *exprParser) parse(minPrecedence int) (Expr, error) {
	left, err := p.parsePrefix()
	if err != nil {
		return nil, err
	}
	for {
		op, ok := infixOperatorOf(p.peek())
		if !ok || op.precedence < minPrecedence {
			return left, nil
		}
		p.next()
		if op.name == "is" {
			negated := p.takeWord("not")
			if !p.takeWord("null") {
				return nil, &SyntaxError{Pos: p.peek().pos, Msg: "expected 'null' after 'is'"}
			}
			left = &IsNullExpr{Target: left, Not: negated}
			continue
		}
		right, err := p.parse(op.precedence + 1)
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{Op: op.name, Left: left, Right: right}
	}
}

func (p *exprParser) parsePrefix() (Expr, error) {
	tok := p.next()
	switch tok.kind {
	case exprString:
		return &LiteralExpr{Kind: LitString, Raw: tok.text, Str: tok.text}, nil
	case exprNumber:
		return parseNumber(tok)
	case exprIdent:
		return p.parseNamed(tok)
	}
	switch tok.text {
	case "(":
		inner, err := p.parse(precedenceLowest)
		if err != nil {
			return nil, err
		}
		if !p.takeSymbol(")") {
			return nil, &SyntaxError{Pos: p.peek().pos, Msg: "expected ')'"}
		}
		return inner, nil
	case "!":
		return p.parseUnary("not", precedencePrefix)
	case "-":
		return p.parseUnary("-", precedencePrefix)
	}
	return nil, unexpectedInExpression(tok)
}

func (p *exprParser) parseUnary(op string, precedence int) (Expr, error) {
	right, err := p.parse(precedence)
	if err != nil {
		return nil, err
	}
	return &UnaryExpr{Op: op, Right: right}, nil
}

func (p *exprParser) parseNamed(tok exprToken) (Expr, error) {
	switch strings.ToLower(tok.text) {
	case "not":
		return p.parseUnary("not", precedenceNot)
	case "true":
		return &LiteralExpr{Kind: LitBool, Raw: tok.text, Bool: true}, nil
	case "false":
		return &LiteralExpr{Kind: LitBool, Raw: tok.text}, nil
	case "null":
		return &LiteralExpr{Kind: LitNull, Raw: tok.text}, nil
	}
	if !p.takeSymbol("(") {
		return &IdentExpr{Name: tok.text}, nil
	}
	call := &CallExpr{Name: tok.text}
	if p.takeSymbol(")") {
		return call, nil
	}
	for {
		arg, err := p.parse(precedenceLowest)
		if err != nil {
			return nil, err
		}
		call.Args = append(call.Args, arg)
		if !p.takeSymbol(",") {
			break
		}
	}
	if !p.takeSymbol(")") {
		return nil, &SyntaxError{Pos: p.peek().pos, Msg: "expected ')' after function arguments"}
	}
	return call, nil
}

func parseNumber(tok exprToken) (Expr, error) {
	digits := strings.TrimRightFunc(tok.text, func(r rune) bool { return r != '.' && (r < '0' || r > '9') })
	if digits != tok.text {
		if ns, ok := table.ParseDuration(tok.text); ok {
			return &LiteralExpr{Kind: LitDuration, Raw: tok.text, I64: ns}, nil
		}
		if bytes, ok := table.ParseByteSize(tok.text); ok {
			return &LiteralExpr{Kind: LitBytes, Raw: tok.text, I64: bytes}, nil
		}
		return nil, &SyntaxError{Pos: tok.pos, Msg: fmt.Sprintf("invalid unit literal %q", tok.text)}
	}
	if strings.Contains(digits, ".") {
		f, err := strconv.ParseFloat(digits, 64)
		if err != nil {
			return nil, &SyntaxError{Pos: tok.pos, Msg: fmt.Sprintf("invalid float literal %q", tok.text)}
		}
		return &LiteralExpr{Kind: LitFloat, Raw: tok.text, F64: f}, nil
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return nil, &SyntaxError{Pos: tok.pos, Msg: fmt.Sprintf("invalid integer literal %q", tok.text)}
	}
	return &LiteralExpr{Kind: LitInt, Raw: tok.text, I64: n}, nil
}
