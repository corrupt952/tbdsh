package engine

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

const maxArithDepth = 64

var (
	errArithDivisionByZero = errors.New("arith: division by zero")
	errArithOverflow       = errors.New("arith: integer overflow")
)

type arithTokKind int

const (
	arithEOF arithTokKind = iota
	arithNum
	arithIdent
	arithSymbol
)

type arithToken struct {
	kind arithTokKind
	text string
	num  int64
}

type arithOperator struct {
	precedence int
	apply      func(left, right int64) (int64, error)
}

var arithBinaryOperators = map[string]arithOperator{
	"||": {1, arithTruth(func(l, r int64) bool { return l != 0 || r != 0 })},
	"&&": {2, arithTruth(func(l, r int64) bool { return l != 0 && r != 0 })},
	"|":  {3, arithValue(func(l, r int64) int64 { return l | r })},
	"^":  {4, arithValue(func(l, r int64) int64 { return l ^ r })},
	"&":  {5, arithValue(func(l, r int64) int64 { return l & r })},
	"==": {6, arithTruth(func(l, r int64) bool { return l == r })},
	"!=": {6, arithTruth(func(l, r int64) bool { return l != r })},
	"<":  {7, arithTruth(func(l, r int64) bool { return l < r })},
	"<=": {7, arithTruth(func(l, r int64) bool { return l <= r })},
	">":  {7, arithTruth(func(l, r int64) bool { return l > r })},
	">=": {7, arithTruth(func(l, r int64) bool { return l >= r })},
	"<<": {8, arithShift(func(l int64, by uint) int64 { return l << by })},
	">>": {8, arithShift(func(l int64, by uint) int64 { return l >> by })},
	"+":  {9, arithValue(func(l, r int64) int64 { return l + r })},
	"-":  {9, arithValue(func(l, r int64) int64 { return l - r })},
	"*":  {10, arithValue(func(l, r int64) int64 { return l * r })},
	"/":  {10, arithDivide},
	"%":  {10, arithRemainder},
}

func arithValue(fn func(l, r int64) int64) func(int64, int64) (int64, error) {
	return func(l, r int64) (int64, error) { return fn(l, r), nil }
}

func arithTruth(fn func(l, r int64) bool) func(int64, int64) (int64, error) {
	return func(l, r int64) (int64, error) { return arithBool(fn(l, r)), nil }
}

func arithBool(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func arithShift(fn func(l int64, by uint) int64) func(int64, int64) (int64, error) {
	return func(l, by int64) (int64, error) {
		if by < 0 {
			return 0, fmt.Errorf("arith: negative shift count %d", by)
		}
		return fn(l, uint(by)), nil
	}
}

func arithDivide(l, r int64) (int64, error) {
	if r == 0 {
		return 0, errArithDivisionByZero
	}
	if l == math.MinInt64 && r == -1 {
		return 0, errArithOverflow
	}
	return l / r, nil
}

func arithRemainder(l, r int64) (int64, error) {
	if r == 0 {
		return 0, errArithDivisionByZero
	}
	return l % r, nil
}

func lexArithInto(src string, tokens []arithToken) ([]arithToken, error) {
	for i := 0; i < len(src); {
		start := i
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || (c >= 0x80 && unicode.IsSpace(rune(c))):
			i++
			continue
		case c >= '0' && c <= '9':
			for i < len(src) && (isHexDigit(src[i]) || src[i] == 'x' || src[i] == 'X') {
				i++
			}
			raw := src[start:i]
			var n int64
			var err error
			if len(raw) == 1 {
				n = int64(raw[0] - '0')
			} else if raw[0] != '0' {
				var v int64
				ok := len(raw) <= 18
				for j := 0; ok && j < len(raw); j++ {
					d := raw[j] - '0'
					if d > 9 {
						ok = false
					} else {
						v = v*10 + int64(d)
					}
				}
				if ok {
					n = v
				} else {
					n, err = strconv.ParseInt(raw, 0, 64)
				}
			} else {
				n, err = strconv.ParseInt(raw, 0, 64)
			}
			if err != nil {
				return nil, fmt.Errorf("arith: invalid integer literal %q: %w", raw, err)
			}
			tokens = append(tokens, arithToken{kind: arithNum, text: raw, num: n})
			continue
		case c == '$' && i+1 < len(src) && isIdentStart(src[i+1]):
			start++
			i += 2
		case isIdentStart(c):
			i++
		}
		if i > start {
			for i < len(src) && isIdentPart(src[i]) {
				i++
			}
			tokens = append(tokens, arithToken{kind: arithIdent, text: src[start:i]})
			continue
		}
		symbol := arithSymbolAt(src[i:])
		if symbol == "" {
			return nil, fmt.Errorf("arith: unexpected character %q at offset %d", src[i], i)
		}
		tokens = append(tokens, arithToken{kind: arithSymbol, text: symbol})
		i += len(symbol)
	}
	return append(tokens, arithToken{kind: arithEOF}), nil
}

func arithSymbolAt(src string) string {
	c := src[0]
	if len(src) >= 2 {
		c2 := src[1]
		switch c {
		case '+':
			if c2 == '+' {
				return "++"
			}
			if c2 == '=' {
				return "+="
			}
		case '-':
			if c2 == '-' {
				return "--"
			}
			if c2 == '=' {
				return "-="
			}
		case '<':
			if c2 == '<' {
				return "<<"
			}
			if c2 == '=' {
				return "<="
			}
		case '>':
			if c2 == '>' {
				return ">>"
			}
			if c2 == '=' {
				return ">="
			}
		case '=':
			if c2 == '=' {
				return "=="
			}
		case '!':
			if c2 == '=' {
				return "!="
			}
		case '&':
			if c2 == '&' {
				return "&&"
			}
		case '|':
			if c2 == '|' {
				return "||"
			}
		case '*':
			if c2 == '=' {
				return "*="
			}
		case '/':
			if c2 == '=' {
				return "/="
			}
		case '%':
			if c2 == '=' {
				return "%="
			}
		}
	}
	switch c {
	case '(', ')', '+', '-', '*', '/', '%', '!', '~', '<', '>', '&', '^', '|', '?', ':', ',', '=':
		return src[:1]
	}
	return ""
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

type arithParser struct {
	tokens []arithToken
	pos    int
	getVar func(string) string
	setVar func(string, string)
	depth  int
}

func evalArith(expr string, getVar func(string) string, setVar func(string, string)) (int64, error) {
	return evalArithAtDepth(expr, getVar, setVar, 0)
}

func evalArithAtDepth(expr string, getVar func(string) string, setVar func(string, string), depth int) (int64, error) {
	if depth >= maxArithDepth {
		return 0, errArithTooDeep()
	}
	var tokBuf [16]arithToken
	tokens, err := lexArithInto(expr, tokBuf[:0])
	if err != nil {
		return 0, err
	}
	p := arithParser{tokens: tokens, getVar: getVar, setVar: setVar, depth: depth}
	if p.peek().kind == arithEOF {
		return 0, nil
	}
	value, err := p.parseSequence(true)
	if err != nil {
		return 0, err
	}
	if rest := p.peek(); rest.kind != arithEOF {
		return 0, fmt.Errorf("arith: unexpected token %q", rest.text)
	}
	return value, nil
}

func errArithTooDeep() error {
	return fmt.Errorf("arith: maximum recursion depth (%d) exceeded", maxArithDepth)
}

func (p *arithParser) peek() arithToken {
	return p.tokens[p.pos]
}

func (p *arithParser) next() arithToken {
	tok := p.tokens[p.pos]
	if tok.kind != arithEOF {
		p.pos++
	}
	return tok
}

func (p *arithParser) take(symbols ...string) string {
	tok := p.peek()
	if tok.kind != arithSymbol {
		return ""
	}
	for _, symbol := range symbols {
		if tok.text == symbol {
			p.next()
			return symbol
		}
	}
	return ""
}

func (p *arithParser) nested(eval bool, parse func(bool) (int64, error)) (int64, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxArithDepth {
		return 0, errArithTooDeep()
	}
	return parse(eval)
}

func (p *arithParser) readVar(name string) (int64, error) {
	if p.getVar == nil {
		return 0, nil
	}
	text := p.getVar(name)
	if text == "" {
		return 0, nil
	}
	if n, ok := parseFastDecimalInt64(text); ok {
		return n, nil
	}
	text = strings.TrimSpace(text)
	if n, err := strconv.ParseInt(text, 0, 64); err == nil {
		return n, nil
	}
	return evalArithAtDepth(text, p.getVar, p.setVar, p.depth+1)
}

func parseFastDecimalInt64(s string) (int64, bool) {
	n := len(s)
	if n == 0 || n > 18 {
		return 0, false
	}
	i := 0
	neg := false
	if s[0] == '-' {
		neg = true
		i = 1
		if i == n {
			return 0, false
		}
	}
	if n-i > 1 && s[i] == '0' {
		return 0, false
	}
	var v int64
	for ; i < n; i++ {
		d := s[i] - '0'
		if d > 9 {
			return 0, false
		}
		v = v*10 + int64(d)
	}
	if neg {
		return -v, true
	}
	return v, true
}

func (p *arithParser) writeVar(name string, value int64) {
	if p.setVar != nil {
		p.setVar(name, strconv.FormatInt(value, 10))
	}
}

func (p *arithParser) parseSequence(eval bool) (int64, error) {
	for {
		value, err := p.parseAssignment(eval)
		if err != nil || p.take(",") == "" {
			return value, err
		}
	}
}

func (p *arithParser) parseAssignment(eval bool) (int64, error) {
	start := p.pos
	name := p.next()
	operator := ""
	if name.kind == arithIdent {
		tok := p.peek()
		if tok.kind == arithSymbol {
			switch tok.text {
			case "=", "+=", "-=", "*=", "/=", "%=":
				p.next()
				operator = tok.text
			}
		}
	}
	if operator == "" {
		p.pos = start
		return p.parseTernary(eval)
	}
	p.depth++
	if p.depth > maxArithDepth {
		p.depth--
		return 0, errArithTooDeep()
	}
	value, err := p.parseAssignment(eval)
	p.depth--
	if err != nil || !eval {
		return 0, err
	}
	if operator != "=" {
		current, err := p.readVar(name.text)
		if err != nil {
			return 0, err
		}
		if value, err = arithBinaryOperators[operator[:1]].apply(current, value); err != nil {
			return 0, err
		}
	}
	p.writeVar(name.text, value)
	return value, nil
}

func (p *arithParser) parseTernary(eval bool) (int64, error) {
	condition, err := p.parseBinary(1, eval)
	if err != nil || p.take("?") == "" {
		return condition, err
	}
	whenTrue, err := p.nested(eval && condition != 0, p.parseSequence)
	if err != nil {
		return 0, err
	}
	if p.take(":") == "" {
		return 0, errors.New("arith: expected ':' in ternary expression")
	}
	whenFalse, err := p.nested(eval && condition == 0, p.parseTernary)
	if err != nil {
		return 0, err
	}
	if condition != 0 {
		return whenTrue, nil
	}
	return whenFalse, nil
}

func (p *arithParser) parseBinary(minPrecedence int, eval bool) (int64, error) {
	left, err := p.parseUnary(eval)
	if err != nil {
		return 0, err
	}
	for {
		symbol := p.peek().text
		operator, ok := arithBinaryOperators[symbol]
		if !ok || operator.precedence < minPrecedence {
			return left, nil
		}
		p.next()
		decided := (symbol == "||" && left != 0) || (symbol == "&&" && left == 0)
		right, err := p.parseBinary(operator.precedence+1, eval && !decided)
		if err != nil {
			return 0, err
		}
		if !eval {
			continue
		}
		if left, err = operator.apply(left, right); err != nil {
			return 0, err
		}
	}
}

func (p *arithParser) parseUnary(eval bool) (int64, error) {
	tok := p.peek()
	if tok.kind != arithSymbol {
		return p.parseOperand(eval)
	}
	switch tok.text {
	case "+", "-", "!", "~", "++", "--":
		p.next()
		symbol := tok.text
		if symbol == "++" || symbol == "--" {
			name := p.next()
			if name.kind != arithIdent {
				return 0, fmt.Errorf("arith: %s requires a variable name", symbol)
			}
			return p.step(name.text, symbol, eval)
		}
		p.depth++
		if p.depth > maxArithDepth {
			p.depth--
			return 0, errArithTooDeep()
		}
		value, err := p.parseUnary(eval)
		p.depth--
		if err != nil || !eval {
			return 0, err
		}
		switch symbol {
		case "-":
			return -value, nil
		case "!":
			return arithBool(value == 0), nil
		case "~":
			return ^value, nil
		}
		return value, nil
	default:
		return p.parseOperand(eval)
	}
}

func (p *arithParser) step(name, symbol string, eval bool) (int64, error) {
	if !eval {
		return 0, nil
	}
	value, err := p.readVar(name)
	if err != nil {
		return 0, err
	}
	if symbol == "++" {
		value++
	} else {
		value--
	}
	p.writeVar(name, value)
	return value, nil
}

func (p *arithParser) parseOperand(eval bool) (int64, error) {
	switch tok := p.next(); {
	case tok.kind == arithNum:
		return tok.num, nil
	case tok.kind == arithIdent:
		return p.parseVariable(tok.text, eval)
	case tok.text == "(":
		value, err := p.nested(eval, p.parseSequence)
		if err != nil {
			return 0, err
		}
		if p.take(")") == "" {
			return 0, errors.New("arith: missing closing ')'")
		}
		return value, nil
	default:
		return 0, fmt.Errorf("arith: unexpected token %q", tok.text)
	}
}

func (p *arithParser) parseVariable(name string, eval bool) (int64, error) {
	symbol := ""
	if tok := p.peek(); tok.kind == arithSymbol && (tok.text == "++" || tok.text == "--") {
		p.next()
		symbol = tok.text
	}
	if !eval {
		return 0, nil
	}
	value, err := p.readVar(name)
	if err != nil || symbol == "" {
		return value, err
	}
	_, err = p.step(name, symbol, eval)
	return value, err
}
