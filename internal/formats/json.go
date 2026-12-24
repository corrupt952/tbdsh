package formats

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"

	"github.com/corrupt952/tbdsh/internal/table"
)

func unmarshalObject(data []byte) (map[string]interface{}, error) {
	var obj map[string]interface{}
	err := json.Unmarshal(data, &obj)
	return obj, err
}

func ParseJSONTable(data []byte) (*table.Table, error) {
	trimmed := bytes.TrimSpace(trimBOM(data))
	if len(trimmed) == 0 {
		return table.New(), nil
	}

	if trimmed[0] == '{' {
		if nl := bytes.IndexByte(trimmed, '\n'); nl >= 0 && len(bytes.TrimSpace(trimmed[nl+1:])) > 0 {
			if tbl, ok := parseNDJSONFast(trimmed); ok {
				return tbl, nil
			}
		}
	}

	if lines, ok := objectLines(trimmed); ok {
		if tbl, ok := parseNDJSONFast(lines); ok {
			return tbl, nil
		}
	}

	var rows []map[string]interface{}
	var order columnOrder
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &rows); err != nil {
			return nil, fmt.Errorf("from-json: %w", err)
		}
		jsonElements(trimmed, func(_, element []byte) { order.addObject(element) })
	} else if single, err := unmarshalObject(trimmed); err == nil && single != nil {
		rows = []map[string]interface{}{single}
		order.addObject(trimmed)
	} else {
		rows, err = parseObjectLines(trimmed, &order)
		if err != nil {
			return nil, fmt.Errorf("from-json (ndjson): %w", err)
		}
	}
	return tableFromObjects(order.names, rows), nil
}

func objectLines(data []byte) ([]byte, bool) {
	if data[0] != '{' && data[0] != '[' || !json.Valid(data) {
		return nil, false
	}
	elements := [][]byte{data}
	if data[0] == '[' {
		elements = elements[:0]
		jsonElements(data, func(_, element []byte) { elements = append(elements, element) })
	}
	var lines bytes.Buffer
	for _, element := range elements {
		switch {
		case element[0] == '{':
			if err := json.Compact(&lines, element); err != nil {
				return nil, false
			}
		case string(element) == "null":
			lines.WriteString("{}")
		default:
			return nil, false
		}
		lines.WriteByte('\n')
	}
	return lines.Bytes(), true
}

type columnOrder struct {
	names []string
	seen  map[string]bool
}

func (o *columnOrder) add(name string) {
	if o.seen == nil {
		o.seen = make(map[string]bool)
	}
	if !o.seen[name] {
		o.seen[name] = true
		o.names = append(o.names, name)
	}
}

func (o *columnOrder) addObject(value []byte) {
	if value[0] != '{' {
		return
	}
	jsonElements(value, func(key, _ []byte) {
		if len(key) > 1 && o.seen[string(key[1:len(key)-1])] && bytes.IndexByte(key, '\\') < 0 {
			return
		}
		o.add(decodeJSONKey(key))
	})
}

func ParseFlattenedJSONTable(data []byte) (*table.Table, error) {
	trimmed := bytes.TrimSpace(trimBOM(data))
	if len(trimmed) == 0 {
		return table.New(), nil
	}
	if trimmed[0] != '{' && trimmed[0] != '[' {
		return nil, fmt.Errorf("not a JSON object or array")
	}
	var decoded interface{}
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return nil, err
	}

	objects := [][]byte{trimmed}
	if items, ok := decoded.([]interface{}); ok {
		for _, item := range items {
			if _, isObject := item.(map[string]interface{}); !isObject {
				return valueColumnTable(items), nil
			}
		}
		objects = objects[:0]
		jsonElements(trimmed, func(_, element []byte) { objects = append(objects, element) })
	}

	var order columnOrder
	rows := make([]map[string]interface{}, len(objects))
	for i, object := range objects {
		rows[i] = make(map[string]interface{})
		if err := flattenJSONObject("", jsonFields(object), rows[i], &order); err != nil {
			return nil, err
		}
	}
	return tableFromObjects(order.names, rows), nil
}

func flattenJSONObject(prefix string, fields []jsonField, row map[string]interface{}, order *columnOrder) error {
	for _, f := range fields {
		name := prefix + f.key
		if f.value[0] == '{' {
			if nested := jsonFields(f.value); len(nested) > 0 {
				if err := flattenJSONObject(name+".", nested, row, order); err != nil {
					return err
				}
				continue
			}
		}
		var v interface{}
		if err := json.Unmarshal(f.value, &v); err != nil {
			return err
		}
		row[name] = v
		order.add(name)
	}
	return nil
}

func valueColumnTable(items []interface{}) *table.Table {
	tbl := emptyStrTable([]string{"value"})
	for _, item := range items {
		pushJSONValue(&tbl.Cols[0], item)
	}
	return tbl
}

func tableFromObjects(names []string, rows []map[string]interface{}) *table.Table {
	tbl := table.New()
	for _, name := range names {
		c := tbl.AddCol(name, InferJSONColType(rows, name))
		for _, r := range rows {
			pushJSONValue(c, r[name])
		}
	}
	return tbl
}

func pushJSONValue(c *table.Column, v interface{}) {
	if v == nil {
		c.PushNull()
		return
	}
	switch c.Type {
	case table.ColBool:
		if bv, ok := v.(bool); ok {
			c.PushBool(bv)
			return
		}
	case table.ColI64:
		switch nv := v.(type) {
		case float64:
			c.PushI64(int64(nv))
			return
		case int64:
			c.PushI64(nv)
			return
		}
	case table.ColF64:
		switch nv := v.(type) {
		case float64:
			c.PushF64(nv)
			return
		case int64:
			c.PushF64(float64(nv))
			return
		}
	default:
		if sv, ok := v.(string); ok {
			c.PushString(sv)
		} else {
			b, _ := json.Marshal(v)
			c.PushString(string(b))
		}
		return
	}
	c.PushNull()
}

func InferJSONColType(rows []map[string]interface{}, name string) table.ColType {
	var g typeGuess
	for _, r := range rows {
		switch v := r[name].(type) {
		case nil:
		case bool:
			g.add(true, false, false)
		case float64:
			isInt := v == math.Trunc(v) && !math.IsInf(v, 0) && v <= float64(math.MaxInt64) && v >= float64(math.MinInt64)
			g.add(false, isInt, true)
		case int64:
			g.add(false, true, true)
		default:
			return table.ColStr
		}
	}
	return g.colType()
}
