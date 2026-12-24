package formats

import (
	"fmt"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type yamlKind uint8

const (
	yamlNull yamlKind = iota
	yamlScalar
	yamlMapping
	yamlSequence
)

type yamlNode struct {
	kind    yamlKind
	line    int
	flow    bool
	text    string
	raw     string
	data    interface{}
	keys    []string
	rawKeys []string
	vals    []*yamlNode
	items   []*yamlNode
}

func (n *yamlNode) isBlockCollection() bool {
	return !n.flow && (n.kind == yamlMapping || n.kind == yamlSequence)
}

func (n *yamlNode) add(key, rawKey string, v *yamlNode) {
	n.keys = append(n.keys, key)
	n.rawKeys = append(n.rawKeys, rawKey)
	n.vals = append(n.vals, v)
}

func (n *yamlNode) value() interface{} {
	switch n.kind {
	case yamlMapping:
		m := make(map[string]interface{}, len(n.keys))
		for i, k := range n.keys {
			m[k] = n.vals[i].value()
		}
		return m
	case yamlSequence:
		list := make([]interface{}, len(n.items))
		for i, item := range n.items {
			list[i] = item.value()
		}
		return list
	}
	return n.data
}

func (f flatTable) addLeaf(section, key string, v *yamlNode) {
	if v.kind == yamlNull || v.kind == yamlScalar && v.data == nil {
		f.addNull(section, key)
		return
	}
	f.add(section, key, v.text)
}

func (f flatTable) addYAML(n *yamlNode, path []string, inItem bool) {
	section := strings.Join(path, ".")
	for i, k := range n.keys {
		v := n.vals[i]
		if !v.isBlockCollection() {
			f.addLeaf(section, k, v)
			continue
		}
		if inItem && i == 0 {
			f.add(section, k, "")
		}
		f.addYAML(v, append(path[:len(path):len(path)], k), false)
	}
	for _, item := range n.items {
		if item.isBlockCollection() {
			f.addYAML(item, path, true)
		} else {
			f.addLeaf(section, "-", item)
		}
	}
}

func ParseYAMLTable(data []byte) (*table.Table, error) {
	docs, err := parseYAML(data)
	if err != nil {
		return nil, fmt.Errorf("from-yaml: %w", err)
	}
	out := newFlatTable()
	for _, doc := range docs {
		out.addYAML(doc, nil, false)
	}
	return out.tbl, nil
}

func ParseYAMLTableNested(data []byte) (*table.Table, error) {
	docs, err := parseYAML(data)
	if err != nil {
		return nil, fmt.Errorf("from-yaml: %w", err)
	}
	root := make(map[string]interface{})
	for _, doc := range docs {
		if doc.kind != yamlMapping {
			return nil, fmt.Errorf("from-yaml: line %d: a top-level list cannot be read as nested", doc.line)
		}
		for i, k := range doc.keys {
			root[k] = doc.vals[i].value()
		}
	}
	return buildNestedRecordTable(root), nil
}
