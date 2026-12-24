package engine

import (
	"encoding/json"
	"sort"
	"strconv"

	"github.com/corrupt952/tbdsh/internal/table"
)

func matchCell(col *table.Column, row int, path getPath) []interface{} {
	if col.IsNull(row) {
		return nil
	}
	matches, _ := matchJSON(col.CellRawString(row), path)
	return matches
}

func matchJSON(raw string, path getPath) ([]interface{}, bool) {
	root, ok := decodeJSON(raw)
	if !ok {
		return nil, false
	}
	return path.match(root)
}

func (p getPath) match(node interface{}) ([]interface{}, bool) {
	if len(p) == 0 {
		return []interface{}{node}, true
	}
	seg, rest := p[0], p[1:]
	if object, ok := node.(map[string]interface{}); ok && seg.kind == getSegField {
		child, exists := object[seg.field]
		if !exists {
			return nil, false
		}
		return rest.match(child)
	}
	array, ok := node.([]interface{})
	if !ok {
		return nil, false
	}
	if seg.kind == getSegWildcard {
		var matches []interface{}
		for _, elem := range array {
			found, _ := rest.match(elem)
			matches = append(matches, found...)
		}
		return matches, true
	}
	index := seg.index
	if seg.kind == getSegField {
		var err error
		if index, err = strconv.Atoi(seg.field); err != nil {
			return nil, false
		}
	}
	if index < 0 || index >= len(array) {
		return nil, false
	}
	return rest.match(array[index])
}

func tableOfMatches(matches []interface{}) *table.Table {
	objects := make([]map[string]interface{}, len(matches))
	found := false
	for i, match := range matches {
		if match == nil {
			continue
		}
		object, ok := match.(map[string]interface{})
		if !ok {
			return tableOfValues("value", matches)
		}
		objects[i] = object
		found = true
	}
	if !found {
		return tableOfValues("value", matches)
	}
	out := table.New()
	for _, name := range objectKeys(objects) {
		values := make([]interface{}, len(objects))
		for i, object := range objects {
			values[i] = object[name]
		}
		out.Cols = append(out.Cols, tableOfValues(name, values).Cols...)
	}
	return out
}

func objectKeys(objects []map[string]interface{}) []string {
	var names []string
	seen := make(map[string]bool)
	for _, object := range objects {
		var added []string
		for name := range object {
			if !seen[name] {
				seen[name] = true
				added = append(added, name)
			}
		}
		sort.Strings(added)
		names = append(names, added...)
	}
	return names
}

func tableOfValues(name string, values []interface{}) *table.Table {
	out := table.New()
	col := out.AddCol(name, commonValueType(values))
	for _, value := range values {
		switch v := value.(type) {
		case nil:
			col.PushNull()
		case bool:
			pushScalar(col, 0, 0, v, v)
		case int64:
			pushScalar(col, v, float64(v), false, v)
		case float64:
			pushScalar(col, int64(v), v, false, v)
		case json.Number:
			i, f := numberValues(v)
			pushScalar(col, i, f, false, v)
		default:
			col.PushString(formatJSONScalar(v))
		}
	}
	return out
}

func pushScalar(col *table.Column, i int64, f float64, b bool, original interface{}) {
	switch col.Type {
	case table.ColI64:
		col.PushI64(i)
	case table.ColF64:
		col.PushF64(f)
	case table.ColBool:
		col.PushBool(b)
	default:
		col.PushString(formatJSONScalar(original))
	}
}

func numberValues(n json.Number) (int64, float64) {
	f, _ := n.Float64()
	if i, err := n.Int64(); err == nil {
		return i, f
	}
	i, _ := floatToInt(f)
	return i, f
}

func numberColumnType(n json.Number) table.ColType {
	if _, err := n.Int64(); err == nil {
		return table.ColI64
	}
	i, f := numberValues(n)
	if float64(i) == f {
		return table.ColI64
	}
	return table.ColF64
}

func commonValueType(values []interface{}) table.ColType {
	types := make(map[table.ColType]bool)
	for _, value := range values {
		switch v := value.(type) {
		case nil:
		case bool:
			types[table.ColBool] = true
		case int64:
			types[table.ColI64] = true
		case float64:
			if v == float64(int64(v)) {
				types[table.ColI64] = true
			} else {
				types[table.ColF64] = true
			}
		case json.Number:
			types[numberColumnType(v)] = true
		default:
			types[table.ColStr] = true
		}
	}
	switch {
	case len(types) == 0 || types[table.ColStr] || (types[table.ColBool] && len(types) > 1):
		return table.ColStr
	case types[table.ColBool]:
		return table.ColBool
	case types[table.ColF64]:
		return table.ColF64
	default:
		return table.ColI64
	}
}

func formatJSONScalar(v interface{}) string {
	switch tv := v.(type) {
	case nil:
		return ""
	case string:
		return tv
	case bool:
		return strconv.FormatBool(tv)
	case float64:
		return strconv.FormatFloat(tv, 'g', -1, 64)
	case int64:
		return strconv.FormatInt(tv, 10)
	case json.Number:
		return tv.String()
	default:
		encoded, _ := json.Marshal(tv)
		return string(encoded)
	}
}
