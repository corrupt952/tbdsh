package formats

import (
	"fmt"
	"strings"
)

type yamlToken struct {
	line int
	col  int
	raw  string
}

type yamlParser struct {
	lines   []string
	next    int
	pending *yamlToken
}

func (p *yamlParser) lineAt(i int) (text string, terminated bool) {
	text = p.lines[i]
	if strings.HasSuffix(text, "\n") {
		text, terminated = text[:len(text)-1], true
	}
	return strings.TrimSuffix(text, "\r"), terminated
}

func isDocumentMarker(line string) bool {
	return line == "---" || line == "..." || strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "---\t")
}

func (p *yamlParser) peek() (yamlToken, bool) {
	if p.pending != nil {
		return *p.pending, true
	}
	for p.next < len(p.lines) {
		text, _ := p.lineAt(p.next)
		if isDocumentMarker(text) {
			break
		}
		isDirective := strings.HasPrefix(text, "%")
		if isDirective || strings.TrimSpace(stripYAMLComment(text)) == "" {
			p.next++
			continue
		}
		return yamlToken{line: p.next + 1, col: countLeadingSpaces(text), raw: strings.TrimLeft(text, " \t")}, true
	}
	return yamlToken{}, false
}

func (p *yamlParser) take() {
	if p.pending != nil {
		p.pending = nil
		return
	}
	p.next++
}

func parseYAML(data []byte) ([]*yamlNode, error) {
	p := &yamlParser{lines: strings.SplitAfter(string(trimBOM(data)), "\n")}
	var docs []*yamlNode
	for p.next < len(p.lines) {
		if text, _ := p.lineAt(p.next); isDocumentMarker(text) {
			if rest := strings.TrimSpace(stripYAMLComment(text[3:])); rest == "" {
				p.next++
				continue
			}
			p.lines[p.next] = "   " + p.lines[p.next][3:]
		}
		tok, ok := p.peek()
		if !ok {
			continue
		}
		if !startsCollection(tok.raw) {
			return nil, fmt.Errorf("line %d: expected key: value or a list item, got %q", tok.line, strings.TrimSpace(tok.raw))
		}
		doc, err := p.node(-1, 0)
		if err != nil {
			return nil, err
		}
		if left, ok := p.peek(); ok {
			return nil, fmt.Errorf("line %d: unexpected %q", left.line, strings.TrimSpace(left.raw))
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

func isSequenceItem(raw string) bool {
	return raw == "-" || strings.HasPrefix(raw, "- ") || strings.HasPrefix(raw, "-\t")
}

func startsCollection(raw string) bool {
	if isSequenceItem(raw) || strings.IndexByte("[{&*!", raw[0]) >= 0 || raw == "?" || strings.HasPrefix(raw, "? ") {
		return true
	}
	_, _, ok := splitYAMLKey(raw)
	return ok
}

func isKeySeparator(s string, i int) bool {
	return s[i] == ':' && (i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t')
}

func splitYAMLKey(raw string) (key, rest string, ok bool) {
	start := 0
	if raw != "" && (raw[0] == '"' || raw[0] == '\'') {
		end := closingQuote(raw)
		if end < 0 {
			return "", "", false
		}
		start = end + 1
		colon := start + len(raw[start:]) - len(strings.TrimLeft(raw[start:], " \t"))
		if colon < len(raw) && isKeySeparator(raw, colon) {
			return raw[:start], raw[colon+1:], true
		}
		return "", "", false
	}
	for i := start; i < len(raw); i++ {
		if raw[i] == '#' && i > 0 && (raw[i-1] == ' ' || raw[i-1] == '\t') {
			break
		}
		if isKeySeparator(raw, i) {
			if key = strings.TrimSpace(raw[:i]); key == "" {
				break
			}
			return key, raw[i+1:], true
		}
	}
	return "", "", false
}

func (p *yamlParser) node(parent, depth int) (*yamlNode, error) {
	tok, _ := p.peek()
	if depth > MaxNestedDepth {
		return nil, fmt.Errorf("line %d: nesting depth exceeds max %d", tok.line, MaxNestedDepth)
	}
	if isSequenceItem(tok.raw) {
		return p.sequence(tok.col, depth)
	}
	if strings.IndexByte("[{", tok.raw[0]) < 0 {
		if _, _, ok := splitYAMLKey(tok.raw); ok {
			return p.mapping(tok.col, depth)
		}
	}
	p.take()
	return p.scalar(tok.raw, parent, tok.line, depth)
}

func (p *yamlParser) sequence(col, depth int) (*yamlNode, error) {
	first, _ := p.peek()
	seq := &yamlNode{kind: yamlSequence, line: first.line}
	for {
		tok, ok := p.peek()
		if !ok || tok.col < col || (tok.col == col && !isSequenceItem(tok.raw)) {
			return seq, nil
		}
		if tok.col > col {
			return nil, fmt.Errorf("line %d: bad indentation", tok.line)
		}
		p.take()
		rest := strings.TrimLeft(tok.raw[1:], " \t")
		item := &yamlNode{line: tok.line}
		var err error
		if strings.TrimSpace(stripYAMLComment(rest)) != "" {
			p.pending = &yamlToken{line: tok.line, col: col + len(tok.raw) - len(rest), raw: rest}
			item, err = p.node(col, depth+1)
		} else if next, ok := p.peek(); ok && next.col > col {
			item, err = p.node(col, depth+1)
		}
		if err != nil {
			return nil, err
		}
		seq.items = append(seq.items, item)
	}
}

func (p *yamlParser) mapping(col, depth int) (*yamlNode, error) {
	first, _ := p.peek()
	m := &yamlNode{kind: yamlMapping, line: first.line}
	for {
		tok, ok := p.peek()
		if !ok || tok.col < col || (tok.col == col && isSequenceItem(tok.raw)) {
			return m, nil
		}
		if tok.col > col {
			return nil, fmt.Errorf("line %d: bad indentation", tok.line)
		}
		rawKey, rest, ok := splitYAMLKey(tok.raw)
		if !ok {
			return nil, fmt.Errorf("line %d: expected key: value, got %q", tok.line, strings.TrimSpace(tok.raw))
		}
		if err := checkYAMLKey(rawKey); err != nil {
			return nil, fmt.Errorf("line %d: %w", tok.line, err)
		}
		p.take()

		v := &yamlNode{line: tok.line}
		var err error
		if strings.TrimSpace(stripYAMLComment(rest)) != "" {
			v, err = p.scalar(strings.TrimLeft(rest, " \t"), col, tok.line, depth+1)
		} else if next, ok := p.peek(); ok && (next.col > col || next.col == col && isSequenceItem(next.raw)) {
			v, err = p.node(col, depth+1)
		}
		if err != nil {
			return nil, err
		}
		key := rawKey
		if isQuoted(rawKey) {
			if key, err = yamlString(rawKey); err != nil {
				return nil, fmt.Errorf("line %d: %w", tok.line, err)
			}
		}
		m.add(key, rawKey, v)
	}
}

func checkYAMLKey(key string) error {
	switch {
	case key == "?" || strings.HasPrefix(key, "? ") || key[0] == '[' || key[0] == '{':
		return fmt.Errorf("composite keys are not supported: %q", key)
	case strings.IndexByte("&*!", key[0]) >= 0:
		return fmt.Errorf("anchors, aliases and tags are not supported: %q", key)
	}
	return nil
}

func (p *yamlParser) scalar(raw string, parent, line, depth int) (*yamlNode, error) {
	value := strings.TrimSpace(stripYAMLComment(raw))
	switch value[0] {
	case '[', '{':
		return p.flowValue(raw, line, depth)
	case '"', '\'':
		return p.quoted(raw, line)
	case '|', '>':
		if chomp, explicit, ok := parseBlockHeader(value); ok {
			s, err := p.block(value[0] == '>', chomp, parent, explicit, line)
			return &yamlNode{kind: yamlScalar, line: line, text: s, raw: value, data: s}, err
		}
	case '&', '*', '!':
		return nil, fmt.Errorf("line %d: anchors, aliases and tags are not supported: %q", line, value)
	}
	if value == "?" || strings.HasPrefix(value, "? ") {
		return nil, fmt.Errorf("line %d: composite keys are not supported", line)
	}
	return p.plain(raw, parent, line)
}

func (p *yamlParser) plain(raw string, parent, line int) (*yamlNode, error) {
	kept := stripYAMLComment(raw)
	parts := []string{strings.TrimSpace(kept)}
	commented := len(kept) < len(raw)
	if hasKeySeparator(parts[0]) {
		return nil, fmt.Errorf("line %d: ': ' is not allowed in an unquoted value: %q", line, parts[0])
	}
	blanks := 0
	for !commented && p.next < len(p.lines) {
		text, _ := p.lineAt(p.next)
		body := strings.TrimSpace(text)
		if body == "" {
			blanks++
			p.next++
			continue
		}
		if countLeadingSpaces(text) <= parent || isDocumentMarker(text) || body[0] == '#' {
			break
		}
		kept = stripYAMLComment(text)
		commented = len(kept) < len(text)
		part := strings.TrimSpace(kept)
		if hasKeySeparator(part) {
			return nil, fmt.Errorf("line %d: ': ' is not allowed in a value continued from line %d", p.next+1, line)
		}
		for ; blanks > 0; blanks-- {
			parts = append(parts, "")
		}
		parts = append(parts, part)
		p.next++
	}
	s := foldFlowLines(parts, false)
	return &yamlNode{kind: yamlScalar, line: line, text: s, raw: s, data: parseConfigScalar(s)}, nil
}

func hasKeySeparator(s string) bool {
	for i := 0; i < len(s); i++ {
		if isKeySeparator(s, i) {
			return true
		}
	}
	return false
}

func (p *yamlParser) gather(raw string, line int, what string) ([]string, error) {
	var scan yamlScan
	parts := []string{trimFlowLine(scan.line(raw))}
	for scan.open() {
		if p.next >= len(p.lines) {
			return nil, fmt.Errorf("line %d: unterminated %s", line, what)
		}
		text, _ := p.lineAt(p.next)
		parts = append(parts, trimFlowLine(scan.line(text)))
		p.next++
	}
	return parts, nil
}

func endsWithUnpairedBackslash(s string) bool {
	return (len(s)-len(strings.TrimRight(s, `\`)))%2 == 1
}

func trimFlowLine(line string) string {
	line = strings.TrimLeft(line, " \t")
	trimmed := strings.TrimRight(line, " \t\r")
	spaceIsEscaped := len(trimmed) < len(line) && endsWithUnpairedBackslash(trimmed)
	if spaceIsEscaped {
		return line[:len(trimmed)+1]
	}
	return trimmed
}

func (p *yamlParser) quoted(raw string, line int) (*yamlNode, error) {
	parts, err := p.gather(raw, line, "quoted value")
	if err != nil {
		return nil, err
	}
	s := foldFlowLines(parts, raw[0] == '"')
	if closingQuote(s) != len(s)-1 {
		return nil, fmt.Errorf("line %d: unexpected text after a quoted value", line)
	}
	inner, err := yamlString(s)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	return &yamlNode{kind: yamlScalar, line: line, text: inner, raw: s, data: inner}, nil
}

func (p *yamlParser) flowValue(raw string, line, depth int) (*yamlNode, error) {
	parts, err := p.gather(raw, line, "flow collection")
	if err != nil {
		return nil, err
	}
	f := yamlFlow{s: foldFlowLines(parts, true)}
	n, err := f.value(depth)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	if rest := strings.TrimSpace(f.s[f.i:]); strings.HasPrefix(rest, ":") {
		return nil, fmt.Errorf("line %d: composite keys are not supported", line)
	} else if rest != "" {
		return nil, fmt.Errorf("line %d: unexpected %q after a flow collection", line, rest)
	}
	n.line = line
	if len(parts) == 1 {
		n.text = f.s
	}
	return n, nil
}

func foldFlowLines(parts []string, escapes bool) string {
	s := parts[0]
	blanks := 0
	for i, part := range parts[1:] {
		if part == "" && i < len(parts)-2 {
			blanks++
			continue
		}
		lineBreakIsEscaped := escapes && endsWithUnpairedBackslash(s)
		if lineBreakIsEscaped {
			s = s[:len(s)-1]
		} else if blanks == 0 {
			s += " "
		}
		s += strings.Repeat("\n", blanks) + part
		blanks = 0
	}
	return s
}

func parseBlockHeader(s string) (chomp byte, indent int, ok bool) {
	for _, c := range []byte(s[1:]) {
		switch {
		case (c == '+' || c == '-') && chomp == 0:
			chomp = c
		case c >= '1' && c <= '9' && indent == 0:
			indent = int(c - '0')
		default:
			return 0, 0, false
		}
	}
	return chomp, indent, true
}

func (p *yamlParser) block(folded bool, chomp byte, parent, explicit, start int) (string, error) {
	indent := 0
	if explicit > 0 {
		indent = parent + explicit
	}
	var lines []string
	lastContent, lastTerminated := 0, false
	for p.next < len(p.lines) {
		raw, terminated := p.lineAt(p.next)
		body := strings.TrimLeft(raw, " ")
		spaces := len(raw) - len(body)
		if body == "" {
			if indent > 0 && spaces > indent {
				lines = append(lines, raw[indent:])
				lastContent, lastTerminated = len(lines), terminated
			} else if raw != "" || terminated {
				lines = append(lines, "")
			}
			p.next++
			continue
		}
		if spaces <= parent {
			break
		}
		if indent == 0 {
			indent = spaces
		}
		if spaces < indent {
			if strings.HasPrefix(body, "#") {
				break
			}
			return "", fmt.Errorf("line %d: line %d of this block scalar is indented too little", start, p.next+1)
		}
		lines = append(lines, raw[indent:])
		lastContent, lastTerminated = len(lines), terminated
		p.next++
	}

	content := lines[:lastContent]
	trailing := len(lines) - lastContent
	var out string
	if folded {
		out = foldBlockLines(content)
	} else {
		out = strings.Join(content, "\n")
	}
	if chomp == '-' {
		return out, nil
	}
	if lastContent > 0 && (trailing > 0 || lastTerminated) {
		out += "\n"
	}
	if chomp == '+' {
		out += strings.Repeat("\n", trailing)
	}
	return out, nil
}

func foldBlockLines(lines []string) string {
	var b strings.Builder
	empties := 0
	started, prevIndented := false, false
	for _, l := range lines {
		if l == "" {
			empties++
			continue
		}
		indented := l[0] == ' ' || l[0] == '\t'
		breaks := empties
		if started {
			if indented || prevIndented {
				breaks++
			} else if empties == 0 {
				b.WriteByte(' ')
			}
		}
		b.WriteString(strings.Repeat("\n", breaks))
		b.WriteString(l)
		started, prevIndented, empties = true, indented, 0
	}
	return b.String()
}

func countLeadingSpaces(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			n++
		case '\t':
			n += 2
		default:
			return n
		}
	}
	return n
}
