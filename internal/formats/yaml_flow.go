package formats

import (
	"fmt"
	"strings"
)

type yamlScan struct {
	quote byte
	depth int
	last  byte
}

func (s *yamlScan) open() bool {
	return s.quote != 0 || s.depth > 0
}

func (s *yamlScan) line(text string) string {
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if s.quote != 0 {
			switch {
			case s.quote == '"' && ch == '\\':
				i++
			case ch == s.quote && ch == '\'' && i+1 < len(text) && text[i+1] == '\'':
				i++
			case ch == s.quote:
				s.quote = 0
				s.last = ch
			}
			continue
		}
		spaceBefore := i == 0 || text[i-1] == ' ' || text[i-1] == '\t'
		valueStart := s.last == 0 || strings.IndexByte("[{,:", s.last) >= 0 || spaceBefore && (s.last == '-' || s.last == '?')
		switch {
		case ch == '#' && spaceBefore:
			return text[:i]
		case (ch == '"' || ch == '\'') && valueStart:
			s.quote = ch
		case (ch == '[' || ch == '{') && (valueStart || s.depth > 0):
			s.depth++
		case (ch == ']' || ch == '}') && s.depth > 0:
			s.depth--
		}
		if ch != ' ' && ch != '\t' {
			s.last = ch
		}
	}
	return text
}

func stripYAMLComment(line string) string {
	var s yamlScan
	return s.line(line)
}

func closingQuote(s string) int {
	for i := 1; i < len(s); i++ {
		switch {
		case s[0] == '"' && s[i] == '\\':
			i++
		case s[0] == '\'' && s[i] == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i++
		case s[i] == s[0]:
			return i
		}
	}
	return -1
}

type yamlFlow struct {
	s string
	i int
}

func (f *yamlFlow) peek() byte {
	for f.i < len(f.s) && strings.IndexByte(" \t\n", f.s[f.i]) >= 0 {
		f.i++
	}
	if f.i < len(f.s) {
		return f.s[f.i]
	}
	return 0
}

func (f *yamlFlow) value(depth int) (*yamlNode, error) {
	if depth > MaxNestedDepth {
		return nil, fmt.Errorf("nested value exceeds max depth %d", MaxNestedDepth)
	}
	switch c := f.peek(); c {
	case '[', '{':
		return f.collection(c, depth)
	case '"', '\'':
		end := closingQuote(f.s[f.i:])
		if end < 0 {
			return nil, fmt.Errorf("unterminated quoted value")
		}
		raw := f.s[f.i : f.i+end+1]
		f.i += len(raw)
		inner, err := yamlString(raw)
		if err != nil {
			return nil, err
		}
		return &yamlNode{kind: yamlScalar, flow: true, text: inner, raw: raw, data: inner}, nil
	case '&', '*', '!':
		return nil, fmt.Errorf("anchors, aliases and tags are not supported: %q", f.s[f.i:])
	case '?':
		return nil, fmt.Errorf("composite keys are not supported")
	}
	start := f.i
	for f.i < len(f.s) && strings.IndexByte("[]{},", f.s[f.i]) < 0 && !f.atSeparator() {
		f.i++
	}
	raw := strings.TrimSpace(f.s[start:f.i])
	if raw == "" {
		return nil, fmt.Errorf("expected a value in %q", f.s)
	}
	return &yamlNode{kind: yamlScalar, flow: true, text: raw, raw: raw, data: parseConfigScalar(raw)}, nil
}

func (f *yamlFlow) atSeparator() bool {
	return f.s[f.i] == ':' && (f.i+1 == len(f.s) || strings.IndexByte(" \t\n,[]{}", f.s[f.i+1]) >= 0)
}

func (f *yamlFlow) collection(open byte, depth int) (*yamlNode, error) {
	n := &yamlNode{kind: yamlSequence, flow: true}
	end := byte(']')
	if open == '{' {
		n.kind, end = yamlMapping, '}'
	}
	f.i++
	for f.peek() != end {
		key, err := f.value(depth + 1)
		if err != nil {
			return nil, err
		}
		var val *yamlNode
		colonNeedsNoSpace := key.kind != yamlScalar || isQuoted(key.raw)
		if c := f.peek(); c == ':' && (colonNeedsNoSpace || f.atSeparator()) {
			f.i++
			val = &yamlNode{flow: true}
			if next := f.peek(); next != ',' && next != end {
				if val, err = f.value(depth + 1); err != nil {
					return nil, err
				}
			}
		}
		if val != nil || n.kind == yamlMapping {
			if key.kind != yamlScalar {
				return nil, fmt.Errorf("composite keys are not supported: %q", f.s)
			}
			if val == nil {
				val = &yamlNode{flow: true}
			}
		}
		switch {
		case n.kind == yamlMapping:
			n.add(key.text, key.raw, val)
		case val != nil:
			pair := &yamlNode{kind: yamlMapping, flow: true}
			pair.add(key.text, key.raw, val)
			pair.finish()
			n.items = append(n.items, pair)
		default:
			n.items = append(n.items, key)
		}
		switch f.peek() {
		case ',':
			f.i++
		case end:
		default:
			return nil, fmt.Errorf("expected , or %c in %q", end, f.s)
		}
	}
	f.i++
	n.finish()
	return n, nil
}

func (n *yamlNode) finish() {
	var parts []string
	for i, v := range n.vals {
		if v.kind == yamlNull {
			parts = append(parts, n.rawKeys[i])
		} else {
			parts = append(parts, n.rawKeys[i]+": "+v.raw)
		}
	}
	for _, item := range n.items {
		parts = append(parts, item.raw)
	}
	open, end := "[", "]"
	if n.kind == yamlMapping {
		open, end = "{", "}"
	}
	n.raw = open + strings.Join(parts, ", ") + end
	n.text = n.raw
}
