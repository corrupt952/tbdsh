package engine

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxTestExprDepth   = 64
	maxArgsReadByCount = 4
)

type testDialect struct {
	and     string
	or      string
	compare map[string]func(lhs, rhs string) (bool, error)
}

var bracketDialect = testDialect{
	and: "&&",
	or:  "||",
	compare: map[string]func(lhs, rhs string) (bool, error){
		"=":  matchesGlob,
		"==": matchesGlob,
		"!=": negated(matchesGlob),
		"=~": matchesRegexp,
	},
}

var testCommandDialect = testDialect{
	and: "-a",
	or:  "-o",
	compare: map[string]func(lhs, rhs string) (bool, error){
		"=":  sameText,
		"==": sameText,
		"!=": negated(sameText),
	},
}

var textOrder = map[string]func(lhs, rhs string) bool{
	"<": func(lhs, rhs string) bool { return lhs < rhs },
	">": func(lhs, rhs string) bool { return lhs > rhs },
}

var integerOrder = map[string]func(lhs, rhs int64) bool{
	"-eq": func(lhs, rhs int64) bool { return lhs == rhs },
	"-ne": func(lhs, rhs int64) bool { return lhs != rhs },
	"-lt": func(lhs, rhs int64) bool { return lhs < rhs },
	"-le": func(lhs, rhs int64) bool { return lhs <= rhs },
	"-gt": func(lhs, rhs int64) bool { return lhs > rhs },
	"-ge": func(lhs, rhs int64) bool { return lhs >= rhs },
}

var textChecks = map[string]func(string) bool{
	"-n": func(arg string) bool { return arg != "" },
	"-z": func(arg string) bool { return arg == "" },
}

var fileChecks = map[string]func(path string) bool{
	"-e": statCheck(func(os.FileInfo) bool { return true }),
	"-f": statCheck(func(info os.FileInfo) bool { return info.Mode().IsRegular() }),
	"-d": statCheck(func(info os.FileInfo) bool { return info.IsDir() }),
	"-r": isReadable,
	"-w": isWritable,
	"-x": isExecutable,
	"-s": statCheck(func(info os.FileInfo) bool { return info.Size() > 0 }),
	"-L": isSymlink,
	"-h": isSymlink,
}

func statCheck(holds func(os.FileInfo) bool) func(string) bool {
	return func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && holds(info)
	}
}

func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func sameText(lhs, rhs string) (bool, error) {
	return lhs == rhs, nil
}

func matchesGlob(lhs, pattern string) (bool, error) {
	re, err := globToRegexp(pattern, true, false)
	if err != nil {
		return false, fmt.Errorf("invalid glob pattern %q: %w", pattern, err)
	}
	return re.MatchString(lhs), nil
}

func matchesRegexp(lhs, pattern string) (bool, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false, fmt.Errorf("invalid regexp %q: %w", pattern, err)
	}
	return re.MatchString(lhs), nil
}

func negated(compare func(lhs, rhs string) (bool, error)) func(lhs, rhs string) (bool, error) {
	return func(lhs, rhs string) (bool, error) {
		holds, err := compare(lhs, rhs)
		return !holds && err == nil, err
	}
}

func evalDoubleBracket(args []string, resolvePath func(string) string) (bool, error) {
	if len(args) == 0 || args[len(args)-1] != "]]" {
		return false, errors.New("missing closing ']]'")
	}
	tokens := args[:len(args)-1]
	if len(tokens) == 0 {
		return false, nil
	}
	return newTestExprParser(bracketDialect, tokens, resolvePath).parse()
}

func evalSingleBracket(args []string, resolvePath func(string) string) (bool, error) {
	if len(args) == 0 || args[len(args)-1] != "]" {
		return false, errors.New("missing closing ']'")
	}
	return evalTestCommand(args[:len(args)-1], resolvePath)
}

func evalTestCommand(args []string, resolvePath func(string) string) (bool, error) {
	if len(args) <= maxArgsReadByCount {
		return evalByArgumentCount(args, resolvePath)
	}
	return newTestExprParser(testCommandDialect, args, resolvePath).parse()
}

func evalByArgumentCount(args []string, resolvePath func(string) string) (bool, error) {
	switch len(args) {
	case 0:
		return false, nil
	case 1:
		return args[0] != "", nil
	case 3:
		switch args[1] {
		case "=", "==":
			return args[0] == args[2], nil
		case "!=":
			return args[0] != args[2], nil
		case "<":
			return args[0] < args[2], nil
		case ">":
			return args[0] > args[2], nil
		case "-eq", "-ne", "-lt", "-le", "-gt", "-ge":
			left, err := parseTestInteger(args[0])
			if err != nil {
				return false, err
			}
			right, err := parseTestInteger(args[2])
			if err != nil {
				return false, err
			}
			switch args[1] {
			case "-eq":
				return left == right, nil
			case "-ne":
				return left != right, nil
			case "-lt":
				return left < right, nil
			case "-le":
				return left <= right, nil
			case "-gt":
				return left > right, nil
			case "-ge":
				return left >= right, nil
			}
		case "-a":
			return args[0] != "" && args[2] != "", nil
		case "-o":
			return args[0] != "" || args[2] != "", nil
		}
	}
	p := newTestExprParser(testCommandDialect, args, resolvePath)
	switch {
	case args[0] == "!":
		holds, err := evalByArgumentCount(args[1:], resolvePath)
		return !holds && err == nil, err
	case args[0] == "(" && args[len(args)-1] == ")":
		return evalByArgumentCount(args[1:len(args)-1], resolvePath)
	case len(args) == 2 && !isUnaryTestOp(args[0]):
		return false, fmt.Errorf("%q: unary operator expected", args[0])
	case len(args) == 3:
		return false, fmt.Errorf("%q: binary operator expected", args[1])
	default:
		return p.parse()
	}
}

type testExprParser struct {
	dialect     testDialect
	tokens      []string
	pos         int
	depth       int
	resolvePath func(string) string
}

func newTestExprParser(dialect testDialect, tokens []string, resolvePath func(string) string) *testExprParser {
	if resolvePath == nil {
		resolvePath = func(path string) string { return path }
	}
	return &testExprParser{dialect: dialect, tokens: tokens, resolvePath: resolvePath}
}

func (p *testExprParser) parse() (bool, error) {
	holds, err := p.parseOr(true)
	if err != nil {
		return false, err
	}
	if p.pos < len(p.tokens) {
		return false, fmt.Errorf("unexpected token %q", p.tokens[p.pos])
	}
	return holds, nil
}

func (p *testExprParser) accept(token string) bool {
	if p.pos < len(p.tokens) && p.tokens[p.pos] == token {
		p.pos++
		return true
	}
	return false
}

func (p *testExprParser) nested(parse func() (bool, error)) (bool, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxTestExprDepth {
		return false, fmt.Errorf("maximum nesting depth (%d) exceeded", maxTestExprDepth)
	}
	return parse()
}

func (p *testExprParser) parseOr(eval bool) (bool, error) {
	left, err := p.parseAnd(eval)
	for err == nil && p.accept(p.dialect.or) {
		var right bool
		right, err = p.parseAnd(eval && !left)
		left = left || right
	}
	return left && err == nil, err
}

func (p *testExprParser) parseAnd(eval bool) (bool, error) {
	left, err := p.parseNot(eval)
	for err == nil && p.accept(p.dialect.and) {
		var right bool
		right, err = p.parseNot(eval && left)
		left = left && right
	}
	return left && err == nil, err
}

func (p *testExprParser) parseNot(eval bool) (bool, error) {
	if !p.accept("!") {
		return p.parsePrimary(eval)
	}
	holds, err := p.nested(func() (bool, error) { return p.parseNot(eval) })
	return eval && err == nil && !holds, err
}

func (p *testExprParser) parsePrimary(eval bool) (bool, error) {
	if p.accept("(") {
		holds, err := p.nested(func() (bool, error) { return p.parseOr(eval) })
		if err == nil && !p.accept(")") {
			err = errors.New("missing closing ')'")
		}
		return holds && err == nil, err
	}
	rest := p.tokens[p.pos:]
	if len(rest) == 0 {
		return false, errors.New("unexpected end of expression")
	}
	followedByBinary := len(rest) >= 2 && p.isBinary(rest[1])
	switch {
	case isUnaryTestOp(rest[0]) && len(rest) >= 2 && (!followedByBinary || len(rest) < 3):
		p.pos += 2
		return eval && p.check(rest[0], rest[1]), nil
	case followedByBinary && len(rest) < 3:
		return false, fmt.Errorf("missing operand after %q", rest[1])
	case followedByBinary:
		p.pos += 3
		if !eval {
			return false, nil
		}
		return p.compare(rest[0], rest[1], rest[2])
	default:
		p.pos++
		return eval && rest[0] != "", nil
	}
}

func isUnaryTestOp(op string) bool {
	return textChecks[op] != nil || fileChecks[op] != nil
}

func (p *testExprParser) isBinary(op string) bool {
	return p.dialect.compare[op] != nil || textOrder[op] != nil || integerOrder[op] != nil
}

func (p *testExprParser) check(op, arg string) bool {
	if holds, ok := textChecks[op]; ok {
		return holds(arg)
	}
	return fileChecks[op](p.resolvePath(arg))
}

func (p *testExprParser) compare(lhs, op, rhs string) (bool, error) {
	if compare, ok := p.dialect.compare[op]; ok {
		return compare(lhs, rhs)
	}
	if ordered, ok := textOrder[op]; ok {
		return ordered(lhs, rhs), nil
	}
	left, err := parseTestInteger(lhs)
	if err != nil {
		return false, err
	}
	right, err := parseTestInteger(rhs)
	if err != nil {
		return false, err
	}
	return integerOrder[op](left, right), nil
}

func parseTestInteger(raw string) (int64, error) {
	if n, ok := parseFastDecimalInt64(raw); ok {
		return n, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("integer expected, got %q", raw)
	}
	return n, nil
}
