package formats

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

const MaxNestedDepth = 64

type flatTable struct {
	tbl *table.Table
}

func newFlatTable() flatTable {
	return flatTable{emptyStrTable([]string{"section", "key", "value"})}
}

func (f flatTable) add(section, key, value string) {
	f.tbl.Cols[0].PushString(section)
	f.tbl.Cols[1].PushString(key)
	f.tbl.Cols[2].PushString(value)
}

func (f flatTable) addNull(section, key string) {
	f.tbl.Cols[0].PushString(section)
	f.tbl.Cols[1].PushString(key)
	f.tbl.Cols[2].PushNull()
}

func buildNestedRecordTable(root map[string]interface{}) *table.Table {
	tbl := table.New()
	if len(root) == 0 {
		return tbl
	}
	keys := make([]string, 0, len(root))
	for k := range root {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch tv := root[k].(type) {
		case nil:
			tbl.AddCol(k, table.ColStr).PushNull()
		case bool:
			tbl.AddCol(k, table.ColBool).PushBool(tv)
		case int64:
			tbl.AddCol(k, table.ColI64).PushI64(tv)
		case float64:
			tbl.AddCol(k, table.ColF64).PushF64(tv)
		case string:
			tbl.AddCol(k, table.ColStr).PushString(tv)
		default:
			b, _ := json.Marshal(tv)
			tbl.AddCol(k, table.ColStr).PushString(string(b))
		}
	}
	return tbl
}

func parseInlineValue(s string, depth int) (interface{}, error) {
	if depth > MaxNestedDepth {
		return nil, fmt.Errorf("nested value exceeds max depth %d", MaxNestedDepth)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	switch s[0] {
	case '"', '\'':
		return tomlString(s)
	case '[', '{':
		if !closesAtEnd(s) {
			return nil, fmt.Errorf("unexpected text after %q", s)
		}
		if s[0] == '[' {
			return parseInlineArray(s[1:len(s)-1], depth)
		}
		return parseInlineTable(s[1:len(s)-1], depth)
	}
	return parseConfigScalar(s), nil
}

func parseInlineArray(inner string, depth int) (interface{}, error) {
	elems, err := splitTopLevelCommas(inner)
	if err != nil {
		return nil, err
	}
	arr := make([]interface{}, 0, len(elems))
	for _, e := range elems {
		v, err := parseInlineValue(e, depth+1)
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
	}
	return arr, nil
}

func parseInlineTable(inner string, depth int) (interface{}, error) {
	m := make(map[string]interface{})
	defined := &tomlDef{}
	pairs, err := splitTopLevelCommas(inner)
	if err != nil {
		return nil, err
	}
	for _, pair := range pairs {
		eq := indexUnquotedChar(pair, '=')
		if eq <= 0 {
			return nil, fmt.Errorf("expected key = value in inline table, got %q", pair)
		}
		parts, err := splitDotKey(pair[:eq])
		if err != nil {
			return nil, err
		}
		if err := defined.assign(parts); err != nil {
			return nil, err
		}
		v, err := parseInlineValue(pair[eq+1:], depth+1)
		if err != nil {
			return nil, err
		}
		target, err := ensureNestedMap(m, parts[:len(parts)-1])
		if err != nil {
			return nil, err
		}
		target[parts[len(parts)-1]] = v
	}
	return m, nil
}

func closesAtEnd(s string) bool {
	depth, end := 0, -1
	scanUnquoted(s, func(i int, ch byte) bool {
		switch ch {
		case '[', '{':
			depth++
		case ']', '}':
			depth--
			if depth == 0 {
				end = i
				return false
			}
		}
		return true
	})
	return end == len(s)-1
}

func parseConfigScalar(s string) interface{} {
	switch strings.ToLower(s) {
	case "true":
		return true
	case "false":
		return false
	case "null", "~":
		return nil
	}
	if iv, err := strconv.ParseInt(strings.ReplaceAll(s, "_", ""), 10, 64); err == nil {
		return iv
	}
	number := strings.ReplaceAll(s, "_", "")
	if fv, err := strconv.ParseFloat(number, 64); err == nil && !exceedsInt64(number) {
		return fv
	}
	return s
}

func splitTopLevelCommas(s string) ([]string, error) {
	var parts []string
	depth := 0
	start := 0
	scanUnquoted(s, func(i int, ch byte) bool {
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
		return true
	})
	if last := strings.TrimSpace(s[start:]); last != "" {
		parts = append(parts, last)
	}
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("missing value before a comma in %q", s)
		}
	}
	return parts, nil
}

func bracketsClosed(s string) bool {
	depth := 0
	scanUnquoted(s, func(_ int, ch byte) bool {
		switch ch {
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		}
		return true
	})
	return depth <= 0
}

func scanUnquoted(s string, fn func(i int, ch byte) bool) {
	var quote byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case quote == '"' && ch == '\\':
			i++
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		default:
			if !fn(i, ch) {
				return
			}
		}
	}
}

func stripConfigComment(line string) string {
	end := len(line)
	scanUnquoted(line, func(i int, ch byte) bool {
		if ch == '#' {
			end = i
			return false
		}
		return true
	})
	return line[:end]
}

func indexUnquotedChar(s string, target byte) int {
	found := -1
	scanUnquoted(s, func(i int, ch byte) bool {
		if ch == target {
			found = i
			return false
		}
		return true
	})
	return found
}

func isQuoted(s string) bool {
	return len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0]
}
