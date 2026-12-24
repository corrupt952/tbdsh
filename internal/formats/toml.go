package formats

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type tomlValue struct {
	raw  string
	text string
	data interface{}
}

type tomlEntry struct {
	header  bool
	isArray bool
	section string
	key     string
	parts   []string
	value   tomlValue
}

type tomlReader struct {
	src  string
	pos  int
	line int
}

func (r *tomlReader) errorf(format string, args ...interface{}) error {
	return errorAtLine(r.line, format, args...)
}

func errorAtLine(line int, format string, args ...interface{}) error {
	return fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...))
}

func (r *tomlReader) restOfLine() string {
	rest := r.src[r.pos:]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		return rest[:nl]
	}
	return rest
}

func (r *tomlReader) nextPhysicalLine() {
	r.pos += len(r.restOfLine()) + 1
	r.line++
}

func (r *tomlReader) advance(n int) {
	r.line += strings.Count(r.src[r.pos:r.pos+n], "\n")
	r.pos += n
}

func (r *tomlReader) skipBlank() {
	for r.pos < len(r.src) {
		switch r.src[r.pos] {
		case ' ', '\t', '\r':
			r.pos++
		case '\n':
			r.advance(1)
		case '#':
			r.pos += len(r.restOfLine())
		default:
			return
		}
	}
}

func (r *tomlReader) endLine() error {
	if rest := strings.TrimSpace(stripConfigComment(r.restOfLine())); rest != "" {
		return r.errorf("unexpected %q after value", rest)
	}
	r.nextPhysicalLine()
	return nil
}

func readTOML(data []byte, emit func(tomlEntry) error) error {
	r := &tomlReader{src: string(trimBOM(data)), line: 1}
	root := &tomlDef{}
	cur := root
	for r.pos < len(r.src) {
		lineNo := r.line
		entry, ok, err := r.entry()
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if entry.header {
			cur, err = root.openTable(entry.parts, entry.isArray)
		} else {
			err = cur.assign(entry.parts)
		}
		if err == nil {
			err = emit(entry)
		}
		if err != nil {
			return fmt.Errorf("line %d: %w", lineNo, err)
		}
	}
	return nil
}

func (r *tomlReader) entry() (tomlEntry, bool, error) {
	raw := r.restOfLine()
	line := strings.TrimSpace(stripConfigComment(raw))
	if line == "" {
		r.nextPhysicalLine()
		return tomlEntry{}, false, nil
	}
	if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
		e := tomlEntry{header: true}
		inner := line[1 : len(line)-1]
		if strings.HasPrefix(line, "[[") && strings.HasSuffix(line, "]]") {
			e.isArray = true
			inner = line[2 : len(line)-2]
		}
		e.section = strings.TrimSpace(inner)
		parts, err := splitDotKey(e.section)
		if err != nil {
			return tomlEntry{}, false, r.errorf("%v", err)
		}
		e.parts = parts
		r.nextPhysicalLine()
		return e, true, nil
	}
	eq := indexUnquotedChar(line, '=')
	if eq <= 0 {
		return tomlEntry{}, false, r.errorf("expected key = value, got %q", line)
	}
	e := tomlEntry{key: strings.TrimSpace(line[:eq])}
	parts, err := splitDotKey(e.key)
	if err != nil {
		return tomlEntry{}, false, r.errorf("%v", err)
	}
	e.parts = parts
	val := strings.TrimSpace(line[eq+1:])

	multiline := strings.HasPrefix(val, `"""`) || strings.HasPrefix(val, "'''")
	if strings.HasPrefix(val, "[") {
		multiline = !bracketsClosed(val) || strings.Contains(val, `"""`) || strings.Contains(val, "'''")
	} else if strings.HasPrefix(val, "{") && !bracketsClosed(val) {
		return tomlEntry{}, false, r.errorf("unterminated inline table")
	}
	if !multiline {
		v, err := oneLineValue(val, 0)
		if err != nil {
			return tomlEntry{}, false, r.errorf("%v", err)
		}
		e.value = v
		r.nextPhysicalLine()
		return e, true, nil
	}

	r.pos += indexUnquotedChar(raw, '=') + 1
	r.pos += len(r.src[r.pos:]) - len(strings.TrimLeft(r.src[r.pos:], " \t"))
	v, err := r.value(0)
	if err != nil {
		return tomlEntry{}, false, err
	}
	e.value = v
	return e, true, r.endLine()
}

func (r *tomlReader) value(depth int) (tomlValue, error) {
	if depth > MaxNestedDepth {
		return tomlValue{}, r.errorf("nested value exceeds max depth %d", MaxNestedDepth)
	}
	rest := r.src[r.pos:]
	switch {
	case strings.HasPrefix(rest, `"""`), strings.HasPrefix(rest, "'''"):
		s, err := r.multilineString(rest[:3])
		if err != nil {
			return tomlValue{}, err
		}
		return tomlValue{raw: strconv.Quote(s), text: s, data: s}, nil
	case strings.HasPrefix(rest, "["):
		return r.array(depth)
	}

	end := r.inlineEnd()
	raw := strings.TrimSpace(r.src[r.pos:end])
	if raw == "" {
		return tomlValue{}, r.errorf("expected a value")
	}
	v, err := oneLineValue(raw, depth)
	if err != nil {
		return tomlValue{}, r.errorf("%v", err)
	}
	r.pos = end
	return v, nil
}

func oneLineValue(raw string, depth int) (tomlValue, error) {
	data, err := parseInlineValue(raw, depth)
	if err != nil {
		return tomlValue{}, err
	}
	v := tomlValue{raw: raw, text: raw, data: data}
	if s, ok := data.(string); ok && raw != "" && (raw[0] == '"' || raw[0] == '\'') {
		v.text = s
	}
	return v, nil
}

func (r *tomlReader) inlineEnd() int {
	line := r.restOfLine()
	end := len(line)
	depth := 0
	scanUnquoted(line, func(i int, ch byte) bool {
		switch {
		case ch == '{' || ch == '[':
			depth++
		case depth > 0 && (ch == '}' || ch == ']'):
			depth--
		case depth == 0 && (ch == ',' || ch == ']' || ch == '#'):
			end = i
			return false
		}
		return true
	})
	return r.pos + end
}

func (r *tomlReader) array(depth int) (tomlValue, error) {
	start := r.line
	r.pos++
	var raws []string
	data := []interface{}{}
	for {
		r.skipBlank()
		if r.pos >= len(r.src) {
			return tomlValue{}, errorAtLine(start, "unterminated array")
		}
		if r.src[r.pos] == ']' {
			break
		}
		v, err := r.value(depth + 1)
		if err != nil {
			return tomlValue{}, err
		}
		raws = append(raws, v.raw)
		data = append(data, v.data)

		r.skipBlank()
		if r.pos >= len(r.src) {
			return tomlValue{}, errorAtLine(start, "unterminated array")
		}
		if r.src[r.pos] == ']' {
			break
		}
		if r.src[r.pos] != ',' {
			return tomlValue{}, r.errorf("expected , or ] in array")
		}
		r.pos++
	}
	r.pos++
	text := "[" + strings.Join(raws, ", ") + "]"
	return tomlValue{raw: text, text: text, data: data}, nil
}

func (r *tomlReader) multilineString(delim string) (string, error) {
	start := r.line
	r.pos += len(delim)
	if strings.HasPrefix(r.src[r.pos:], "\r\n") {
		r.advance(2)
	} else if strings.HasPrefix(r.src[r.pos:], "\n") {
		r.advance(1)
	}
	quote := delim[0]
	var b strings.Builder
	for r.pos < len(r.src) {
		rest := r.src[r.pos:]
		switch {
		case strings.HasPrefix(rest, delim):
			n := len(rest) - len(strings.TrimLeft(rest, delim[:1]))
			if n > 5 {
				return "", r.errorf("too many quotes at the end of a string")
			}
			b.WriteString(rest[:n-3])
			r.pos += n
			return b.String(), nil
		case strings.HasPrefix(rest, "\r\n"):
			r.pos++
		case quote == '"' && rest[0] == '\\':
			if err := r.escape(&b); err != nil {
				return "", err
			}
		default:
			b.WriteByte(rest[0])
			r.advance(1)
		}
	}
	return "", errorAtLine(start, "unterminated multi-line string")
}

func (r *tomlReader) escape(b *strings.Builder) error {
	rest := r.src[r.pos+1:]
	if strings.HasPrefix(strings.TrimLeft(rest, " \t\r"), "\n") {
		r.advance(1 + len(rest) - len(strings.TrimLeft(rest, " \t\r\n")))
		return nil
	}
	v, n, err := decodeTOMLEscape(rest)
	if err != nil {
		return r.errorf("%v", err)
	}
	b.WriteString(v)
	r.pos += 1 + n
	return nil
}

func ParseTOMLTable(data []byte) (*table.Table, error) {
	out := newFlatTable()
	section := ""
	err := readTOML(data, func(e tomlEntry) error {
		if e.header {
			section = e.section
		} else {
			key := e.key
			if len(e.parts) == 1 {
				key = e.parts[0]
			}
			out.add(section, key, e.value.text)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("from-toml: %w", err)
	}
	return out.tbl, nil
}

func ParseTOMLTableNested(data []byte) (*table.Table, error) {
	root := make(map[string]interface{})
	cur := root
	err := readTOML(data, func(e tomlEntry) error {
		if e.header {
			next, err := openTOMLTable(root, e.parts, e.isArray)
			cur = next
			return err
		}
		last := len(e.parts) - 1
		target, err := ensureNestedMap(cur, e.parts[:last])
		if err != nil {
			return err
		}
		target[e.parts[last]] = e.value.data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("from-toml: %w", err)
	}
	return buildNestedRecordTable(root), nil
}

func openTOMLTable(root map[string]interface{}, parts []string, isArray bool) (map[string]interface{}, error) {
	if !isArray {
		return ensureNestedMap(root, parts)
	}
	parent, err := ensureNestedMap(root, parts[:len(parts)-1])
	if err != nil {
		return nil, err
	}
	leaf := parts[len(parts)-1]
	item := make(map[string]interface{})
	existing, _ := parent[leaf].([]interface{})
	parent[leaf] = append(existing, item)
	return item, nil
}

func ensureNestedMap(root map[string]interface{}, parts []string) (map[string]interface{}, error) {
	if len(parts) > MaxNestedDepth {
		return nil, fmt.Errorf("nesting depth exceeds max %d", MaxNestedDepth)
	}
	cur := root
	for _, p := range parts {
		if next, ok := cur[p].(map[string]interface{}); ok {
			cur = next
			continue
		}
		if arr, ok := cur[p].([]interface{}); ok && len(arr) > 0 {
			if last, ok := arr[len(arr)-1].(map[string]interface{}); ok {
				cur = last
				continue
			}
		}
		nm := make(map[string]interface{})
		cur[p] = nm
		cur = nm
	}
	return cur, nil
}
