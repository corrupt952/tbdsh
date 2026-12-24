package formats

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

var tomlEscapes = map[byte]string{
	'b': "\b", 't': "\t", 'n': "\n", 'f': "\f", 'r': "\r", 'e': "\x1b", '"': `"`, '\\': `\`,
}

var yamlEscapes = map[byte]string{
	'0': "\x00", 'a': "\a", 'b': "\b", 't': "\t", '\t': "\t", 'n': "\n", 'v': "\v", 'f': "\f",
	'r': "\r", 'e': "\x1b", ' ': " ", '"': `"`, '/': "/", '\\': `\`,
	'N': "\u0085", '_': "\u00a0", 'L': "\u2028", 'P': "\u2029",
}

func hexRune(s string, digits int) (rune, bool) {
	if len(s) < digits {
		return 0, false
	}
	n, err := strconv.ParseUint(s[:digits], 16, 32)
	return rune(n), err == nil
}

func unknownEscape(s string) error {
	r, _ := utf8.DecodeRuneInString(s)
	return fmt.Errorf("invalid escape \\%c", r)
}

func decodeTOMLEscape(s string) (string, int, error) {
	if s == "" {
		return "", 0, fmt.Errorf("unterminated string")
	}
	if v, ok := tomlEscapes[s[0]]; ok {
		return v, 1, nil
	}
	if digits := map[byte]int{'u': 4, 'U': 8}[s[0]]; digits > 0 {
		if r, ok := hexRune(s[1:], digits); ok && utf8.ValidRune(r) {
			return string(r), 1 + digits, nil
		}
	}
	return "", 0, unknownEscape(s)
}

func decodeYAMLEscape(s string) (string, int, error) {
	if s == "" {
		return "", 0, fmt.Errorf("unterminated string")
	}
	if v, ok := yamlEscapes[s[0]]; ok {
		return v, 1, nil
	}
	digits := map[byte]int{'x': 2, 'u': 4, 'U': 8}[s[0]]
	r, ok := hexRune(s[1:], digits)
	if digits == 0 || !ok {
		return "", 0, unknownEscape(s)
	}
	used := 1 + digits
	if utf16.IsSurrogate(r) && strings.HasPrefix(s[used:], `\u`) {
		if low, ok := hexRune(s[used+2:], 4); ok {
			if pair := utf16.DecodeRune(r, low); pair != utf8.RuneError {
				return string(pair), used + 6, nil
			}
		}
	}
	if !utf8.ValidRune(r) {
		return "", 0, unknownEscape(s)
	}
	return string(r), used, nil
}

func decodeQuoted(s string, escape func(string) (string, int, error)) (string, int, error) {
	quote := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch {
		case quote == '"' && s[i] == '\\':
			v, n, err := escape(s[i+1:])
			if err != nil {
				return "", 0, err
			}
			b.WriteString(v)
			i += n
		case s[i] == quote:
			return b.String(), i + 1, nil
		default:
			b.WriteByte(s[i])
		}
	}
	return "", 0, fmt.Errorf("unterminated string")
}

func tomlString(s string) (string, error) {
	v, n, err := decodeQuoted(s, decodeTOMLEscape)
	if err == nil && n != len(s) {
		err = fmt.Errorf("unexpected %q after a string", strings.TrimSpace(s[n:]))
	}
	return v, err
}

func yamlString(s string) (string, error) {
	if s[0] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), nil
	}
	v, _, err := decodeQuoted(s, decodeYAMLEscape)
	return v, err
}
