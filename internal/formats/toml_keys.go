package formats

import (
	"fmt"
	"strings"
)

func splitDotKey(s string) ([]string, error) {
	var dots []int
	scanUnquoted(s, func(i int, ch byte) bool {
		if ch == '.' {
			dots = append(dots, i)
		}
		return true
	})
	parts := make([]string, 0, len(dots)+1)
	start := 0
	for _, end := range append(dots, len(s)) {
		part := strings.TrimSpace(s[start:end])
		start = end + 1
		switch {
		case part == "":
			return nil, fmt.Errorf("empty key in %q", s)
		case part[0] == '"' || part[0] == '\'':
			v, err := tomlString(part)
			if err != nil {
				return nil, err
			}
			parts = append(parts, v)
		default:
			parts = append(parts, part)
		}
	}
	return parts, nil
}

type tomlDefKind uint8

const (
	tomlImplicit tomlDefKind = iota
	tomlHeaderTable
	tomlDottedTable
	tomlTableArray
	tomlAssigned
)

type tomlDef struct {
	kind     tomlDefKind
	children map[string]*tomlDef
}

func (d *tomlDef) child(name string, kind tomlDefKind) (*tomlDef, bool) {
	if c, ok := d.children[name]; ok {
		return c, false
	}
	if d.children == nil {
		d.children = make(map[string]*tomlDef)
	}
	c := &tomlDef{kind: kind}
	d.children[name] = c
	return c, true
}

func redefined(parts []string) error {
	return fmt.Errorf("%q is already defined", strings.Join(parts, "."))
}

func (d *tomlDef) openTable(parts []string, isArray bool) (*tomlDef, error) {
	last := len(parts) - 1
	for i, p := range parts[:last] {
		d, _ = d.child(p, tomlImplicit)
		if d.kind == tomlAssigned {
			return nil, redefined(parts[:i+1])
		}
	}
	kind := tomlHeaderTable
	if isArray {
		kind = tomlTableArray
	}
	leaf, created := d.child(parts[last], kind)
	switch {
	case created:
	case isArray && leaf.kind == tomlTableArray:
		leaf.children = nil
	case !isArray && leaf.kind == tomlImplicit:
		leaf.kind = tomlHeaderTable
	default:
		return nil, redefined(parts)
	}
	return leaf, nil
}

func (d *tomlDef) assign(parts []string) error {
	last := len(parts) - 1
	for i, p := range parts[:last] {
		d, _ = d.child(p, tomlDottedTable)
		switch d.kind {
		case tomlImplicit:
			d.kind = tomlDottedTable
		case tomlDottedTable:
		default:
			return redefined(parts[:i+1])
		}
	}
	if _, created := d.child(parts[last], tomlAssigned); !created {
		return redefined(parts)
	}
	return nil
}
