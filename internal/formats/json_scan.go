package formats

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

type jsonField struct {
	key   string
	value []byte
}

func skipJSONSpace(data []byte, i int) int {
	for i < len(data) && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r') {
		i++
	}
	return i
}

func jsonValueEnd(data []byte, i int) int {
	switch data[i] {
	case '{', '[':
		end, _ := SkipJSONNested(data, i)
		return end
	case '"':
		for i++; data[i] != '"'; i++ {
			if data[i] == '\\' {
				i++
			}
		}
		return i + 1
	}
	for i < len(data) && bytes.IndexByte([]byte(",}] \t\r\n"), data[i]) < 0 {
		i++
	}
	return i
}

func jsonElements(data []byte, visit func(key, value []byte)) {
	object := data[0] == '{'
	i := skipJSONSpace(data, 1)
	for data[i] != '}' && data[i] != ']' {
		var key []byte
		if object {
			end := jsonValueEnd(data, i)
			key = data[i:end]
			i = skipJSONSpace(data, skipJSONSpace(data, end)+1)
		}
		end := jsonValueEnd(data, i)
		visit(key, data[i:end])
		i = skipJSONSpace(data, end)
		if data[i] == ',' {
			i = skipJSONSpace(data, i+1)
		}
	}
}

func decodeJSONKey(raw []byte) string {
	if bytes.IndexByte(raw, '\\') < 0 && utf8.Valid(raw) {
		return string(raw[1 : len(raw)-1])
	}
	var key string
	_ = json.Unmarshal(raw, &key)
	return key
}

func jsonFields(object []byte) []jsonField {
	var fields []jsonField
	index := make(map[string]int)
	jsonElements(object, func(rawKey, value []byte) {
		key := decodeJSONKey(rawKey)
		if i, ok := index[key]; ok {
			fields[i].value = value
			return
		}
		index[key] = len(fields)
		fields = append(fields, jsonField{key, value})
	})
	return fields
}
