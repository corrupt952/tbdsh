package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func decodeJSONContainer(s string) any {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") && !strings.HasPrefix(s, "{") {
		return nil
	}
	container, _ := decodeJSON(s)
	return container
}

func decodeJSON(s string) (any, bool) {
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(s)))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, false
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, false
	}
	return out, true
}

func jsonGetPath(root any, path string) (any, bool) {
	cur := root
	i := 0
	n := len(path)
	for i < n {
		if path[i] == '.' {
			i++
			continue
		}
		if path[i] == '[' {
			end := strings.IndexByte(path[i+1:], ']')
			if end < 0 {
				return nil, false
			}
			idx, err := strconv.Atoi(strings.TrimSpace(path[i+1 : i+1+end]))
			if err != nil || idx < 0 {
				return nil, false
			}
			arr, ok := cur.([]any)
			if !ok || idx >= len(arr) {
				return nil, false
			}
			cur = arr[idx]
			i += end + 2
			continue
		}
		start := i
		for i < n && path[i] != '.' && path[i] != '[' {
			i++
		}
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := obj[path[start:i]]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func jsonToValue(v any) value {
	switch x := v.(type) {
	case nil:
		return nullVal()
	case json.Number:
		if iv, err := x.Int64(); err == nil {
			return i64Val(iv)
		}
		if fv, err := x.Float64(); err == nil {
			return f64Val(fv)
		}
		return strVal(x.String())
	case bool:
		return boolVal(x)
	case string:
		return strVal(x)
	}
	if b, err := json.Marshal(v); err == nil {
		return strVal(string(b))
	}
	return strVal(fmt.Sprint(v))
}
