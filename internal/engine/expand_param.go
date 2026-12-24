package engine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

func evalParamExp(expr string, lookup func(string) (string, bool), assign func(string, string), expand func(string) string) (string, error) {
	if strings.HasPrefix(expr, "${") && syntax.SkipQuotedOrExpansion(expr, 0) == len(expr) {
		expr = strings.TrimSuffix(strings.TrimPrefix(expr, "${"), "}")
	}
	if expr == "" {
		return "", fmt.Errorf("param: empty parameter expansion")
	}
	if name := expr[1:]; expr[0] == '#' && name != "" && scanParamName(name) == len(name) {
		value, _ := lookup(name)
		return strconv.Itoa(utf8.RuneCountInString(value)), nil
	}

	nameLen := scanParamName(expr)
	if nameLen == 0 {
		return "", fmt.Errorf("param: bad substitution %q", expr)
	}
	p := paramExpansion{name: expr[:nameLen], assign: assign, expand: expand}
	p.value, p.isSet = lookup(p.name)
	operation := expr[nameLen:]
	if operation == "" {
		return p.value, nil
	}
	if operation[0] == ':' {
		if len(operation) > 1 && strings.IndexByte("-=+?", operation[1]) >= 0 {
			p.isSet = p.isSet && p.value != ""
			return p.substitute(operation[1:], "parameter null or not set")
		}
		return p.substring(operation[1:])
	}
	switch operation[0] {
	case '-', '=', '+', '?':
		return p.substitute(operation, "parameter not set")
	case '#', '%':
		return p.strip(operation)
	case '/':
		return p.replace(operation[1:])
	case '^', ',':
		if changed, ok := p.changeCase(operation); ok {
			return changed, nil
		}
	}
	return "", fmt.Errorf("param: unsupported substitution %q", expr)
}

type paramExpansion struct {
	name   string
	value  string
	isSet  bool
	assign func(string, string)
	expand func(string) string
}

func (p paramExpansion) substitute(operation, unsetMessage string) (string, error) {
	word := operation[1:]
	switch operation[0] {
	case '+':
		if p.isSet {
			return p.expand(word), nil
		}
		return "", nil
	case '=':
		if !p.isSet {
			p.value = p.expand(word)
			p.assign(p.name, p.value)
		}
	case '-':
		if !p.isSet {
			return p.expand(word), nil
		}
	case '?':
		if !p.isSet {
			if message := p.expand(word); message != "" {
				unsetMessage = message
			}
			return "", fmt.Errorf("%s: %s", p.name, unsetMessage)
		}
	}
	return p.value, nil
}

func (p paramExpansion) changeCase(operation string) (string, bool) {
	switch operation {
	case "^":
		return mapFirstRune(p.value, unicode.ToUpper), true
	case "^^":
		return strings.ToUpper(p.value), true
	case ",":
		return mapFirstRune(p.value, unicode.ToLower), true
	case ",,":
		return strings.ToLower(p.value), true
	}
	return "", false
}

func (p paramExpansion) substring(spec string) (string, error) {
	offsetText, lengthText, hasLength := strings.Cut(spec, ":")
	runes := []rune(p.value)
	offset, err := p.substringNumber("offset", offsetText)
	if err != nil {
		return "", err
	}
	start := clamp(fromEndIfNegative(offset, len(runes)), 0, len(runes))
	if !hasLength {
		return string(runes[start:]), nil
	}
	length, err := p.substringNumber("length", lengthText)
	if err != nil {
		return "", err
	}
	end := len(runes)
	if length < 0 {
		end = len(runes) + length
	} else if length < len(runes)-start {
		end = start + length
	}
	if end < start {
		return "", nil
	}
	return string(runes[start:end]), nil
}

func (p paramExpansion) substringNumber(what, text string) (int, error) {
	text = strings.TrimSpace(p.expand(text))
	if text == "" {
		return 0, fmt.Errorf("param: missing substring %s", what)
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("param: invalid substring %s %q: %w", what, text, err)
	}
	return n, nil
}

func fromEndIfNegative(n, length int) int {
	if n < 0 {
		return length + n
	}
	return n
}

func clamp(n, low, high int) int {
	if n < low {
		return low
	}
	if n > high {
		return high
	}
	return n
}

func (p paramExpansion) strip(operation string) (string, error) {
	fromStart := operation[0] == '#'
	pattern := operation[1:]
	longest := pattern != "" && pattern[0] == operation[0]
	if longest {
		pattern = pattern[1:]
	}
	pattern = p.expand(pattern)
	if pattern == "" {
		return p.value, nil
	}
	if fromStart {
		return stripPrefixGlob(p.value, pattern, longest)
	}
	return stripSuffixGlob(p.value, pattern, longest)
}

func (p paramExpansion) replace(body string) (string, error) {
	all := strings.HasPrefix(body, "/")
	if all {
		body = body[1:]
	}
	pattern, replacement := splitAtUnescapedSlash(body)
	pattern = p.expand(pattern)
	if pattern == "" {
		return p.value, nil
	}
	re, err := compileParamPattern(globToRegexpPattern(pattern, false, false, false), pattern)
	if err != nil {
		return "", err
	}
	replacement = p.expand(replacement)
	if all {
		return re.ReplaceAllLiteralString(p.value, replacement), nil
	}
	match := re.FindStringIndex(p.value)
	if match == nil {
		return p.value, nil
	}
	return p.value[:match[0]] + replacement + p.value[match[1]:], nil
}

func splitAtUnescapedSlash(s string) (before, after string) {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '/':
			return s[:i], s[i+1:]
		}
	}
	return s, ""
}

func scanParamName(s string) int {
	if s == "" {
		return 0
	}
	n := 1
	switch {
	case isIdentStart(s[0]):
		for n < len(s) && isIdentPart(s[n]) {
			n++
		}
	case s[0] >= '0' && s[0] <= '9':
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
	case strings.IndexByte("?#@*$!-", s[0]) < 0:
		return 0
	}
	return n
}

func mapFirstRune(s string, fn func(rune) rune) string {
	if s == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(fn(r)) + s[size:]
}

func globToRegexpPattern(pattern string, atStart, atEnd, nonGreedy bool) string {
	var out strings.Builder
	if atStart {
		out.WriteByte('^')
	}
	out.WriteString("(?s:")
	for i := 0; i < len(pattern); {
		switch c := pattern[i]; {
		case c == '\\' && i+1 < len(pattern):
			r, size := utf8.DecodeRuneInString(pattern[i+1:])
			out.WriteString(regexp.QuoteMeta(string(r)))
			i += 1 + size
		case c == '*':
			out.WriteString(".*")
			if nonGreedy {
				out.WriteByte('?')
			}
			i++
		case c == '?':
			out.WriteByte('.')
			i++
		case c == '[' && globClassEnd(pattern, i) > 0:
			end := globClassEnd(pattern, i)
			writeGlobClass(&out, pattern[i+1:end])
			i = end + 1
		default:
			r, size := utf8.DecodeRuneInString(pattern[i:])
			out.WriteString(regexp.QuoteMeta(string(r)))
			i += size
		}
	}
	out.WriteByte(')')
	if atEnd {
		out.WriteByte('$')
	}
	return out.String()
}

func writeGlobClass(out *strings.Builder, members string) {
	out.WriteByte('[')
	if members[0] == '!' || members[0] == '^' {
		out.WriteByte('^')
		members = members[1:]
	}
	for i := 0; i < len(members); {
		if members[i] == '\\' && i+1 < len(members) {
			out.WriteByte('\\')
			i++
		}
		r, size := utf8.DecodeRuneInString(members[i:])
		out.WriteRune(r)
		i += size
	}
	out.WriteByte(']')
}

func globClassEnd(pattern string, open int) int {
	i := open + 1
	if i < len(pattern) && (pattern[i] == '!' || pattern[i] == '^') {
		i++
	}
	if i < len(pattern) && pattern[i] == ']' {
		i++
	}
	for ; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case ']':
			return i
		}
	}
	return -1
}

func globToRegexp(pattern string, anchored bool, nonGreedy bool) (*regexp.Regexp, error) {
	return regexp.Compile(globToRegexpPattern(pattern, anchored, anchored, nonGreedy))
}

func compileParamPattern(expression, pattern string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(expression)
	if err != nil {
		return nil, fmt.Errorf("param: invalid pattern %q: %w", pattern, err)
	}
	return re, nil
}

func stripPrefixGlob(value, pattern string, longest bool) (string, error) {
	re, err := compileParamPattern(globToRegexpPattern(pattern, true, false, !longest), pattern)
	if err != nil {
		return "", err
	}
	match := re.FindStringIndex(value)
	if match == nil {
		return value, nil
	}
	return value[match[1]:], nil
}

func stripSuffixGlob(value, pattern string, longest bool) (string, error) {
	re, err := compileParamPattern(globToRegexpPattern(pattern, true, true, false), pattern)
	if err != nil {
		return "", err
	}
	shortest := -1
	for i := 0; i <= len(value); i++ {
		if i < len(value) && !utf8.RuneStart(value[i]) {
			continue
		}
		if !re.MatchString(value[i:]) {
			continue
		}
		if longest {
			return value[:i], nil
		}
		shortest = i
	}
	if shortest < 0 {
		return value, nil
	}
	return value[:shortest], nil
}
