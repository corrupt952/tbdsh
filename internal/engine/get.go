package engine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type getSegKind uint8

const (
	getSegField getSegKind = iota
	getSegIndex
	getSegWildcard
)

type getPathSeg struct {
	kind  getSegKind
	field string
	index int
}

type getPath []getPathSeg

func parseGetPath(path string) (getPath, error) {
	var segs getPath
	for i := 0; i < len(path); {
		switch path[i] {
		case '.':
			i++
		case '[':
			length := strings.IndexByte(path[i:], ']')
			if length < 0 {
				return nil, fmt.Errorf("get: unclosed '[' in path %q", path)
			}
			seg, err := parseGetIndex(path[i+1:i+length], path)
			if err != nil {
				return nil, err
			}
			segs = append(segs, seg)
			i += length + 1
		default:
			end := i
			for end < len(path) && path[end] != '.' && path[end] != '[' {
				end++
			}
			segs = append(segs, getPathSeg{kind: getSegField, field: path[i:end]})
			i = end
		}
	}
	if len(segs) == 0 {
		return nil, errors.New("get: empty path")
	}
	return segs, nil
}

func parseGetIndex(raw, path string) (getPathSeg, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "*" {
		return getPathSeg{kind: getSegWildcard}, nil
	}
	index, err := strconv.Atoi(raw)
	if err != nil || index < 0 {
		return getPathSeg{}, fmt.Errorf("get: invalid array index %q in path %q", raw, path)
	}
	return getPathSeg{kind: getSegIndex, index: index}, nil
}

func (p getPath) hasWildcard() bool {
	for _, seg := range p {
		if seg.kind == getSegWildcard {
			return true
		}
	}
	return false
}

func (p getPath) columnName() string {
	if p.hasWildcard() {
		return "value"
	}
	last := p[len(p)-1]
	if last.kind == getSegIndex {
		return strconv.Itoa(last.index)
	}
	return last.field
}

func (p getPath) result(matches []interface{}) *table.Table {
	if p.hasWildcard() {
		return tableOfMatches(matches)
	}
	var first interface{}
	if len(matches) > 0 {
		first = matches[0]
	}
	return tableOfValues(p.columnName(), []interface{}{first})
}

func opGet(tbl *table.Table, args []string) (*table.Table, error) {
	if tbl == nil {
		return nil, errors.New("get: no input table")
	}
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return nil, errors.New("get: usage: get <dot.path>")
	}
	source := strings.TrimSpace(args[0])
	path, err := parseGetPath(source)
	if err != nil {
		return nil, err
	}
	if !path.hasWildcard() && isConfigTable(tbl) {
		if out, ok := getFromConfigTable(tbl, source); ok {
			return out, nil
		}
	}
	for _, lookup := range []func(*table.Table, getPath) (*table.Table, bool){getFromRow, getFromColumn, getFromSingleCell} {
		if out, ok := lookup(tbl, path); ok {
			return out, nil
		}
	}
	return path.result(nil), fmt.Errorf("get: path %q not found", source)
}

func getFromRow(tbl *table.Table, path getPath) (*table.Table, bool) {
	if path[0].kind != getSegField {
		return nil, false
	}
	row, err := strconv.Atoi(path[0].field)
	if err != nil || row < 0 || row >= tbl.RowCount() {
		return nil, false
	}
	if len(path) == 1 {
		return tbl.Materialize([]int{row}), true
	}
	ci := -1
	if path[1].kind == getSegField {
		ci = tbl.FindCol(path[1].field)
	}
	if ci < 0 {
		return nil, false
	}
	if len(path) == 2 {
		cell := tbl.Materialize([]int{row}).Cols[ci]
		return &table.Table{Cols: []table.Column{cell}}, true
	}
	matches := matchCell(&tbl.Cols[ci], row, path[2:])
	if len(matches) == 0 {
		return tableOfValues(path.columnName(), []interface{}{nil}), true
	}
	return path.result(matches), true
}

func getFromColumn(tbl *table.Table, path getPath) (*table.Table, bool) {
	ci := -1
	if path[0].kind == getSegField {
		ci = tbl.FindCol(path[0].field)
	}
	if ci < 0 {
		return nil, false
	}
	col := &tbl.Cols[ci]
	if len(path) == 1 {
		return &table.Table{Cols: []table.Column{cloneColumn(col)}}, true
	}
	var matches []interface{}
	for r := 0; r < tbl.RowCount(); r++ {
		found := matchCell(col, r, path[1:])
		switch {
		case path.hasWildcard():
			matches = append(matches, found...)
		case len(found) == 0:
			matches = append(matches, nil)
		default:
			matches = append(matches, found[0])
		}
	}
	if path.hasWildcard() {
		return tableOfMatches(matches), true
	}
	return tableOfValues(path.columnName(), matches), true
}

func getFromSingleCell(tbl *table.Table, path getPath) (*table.Table, bool) {
	if tbl.RowCount() != 1 {
		return nil, false
	}
	for ci := range tbl.Cols {
		col := &tbl.Cols[ci]
		if col.IsNull(0) || col.Type != table.ColStr {
			continue
		}
		if matches, ok := matchJSON(col.StrAt(0), path); ok {
			return path.result(matches), true
		}
	}
	return nil, false
}

func isConfigTable(tbl *table.Table) bool {
	if len(tbl.Cols) != 3 {
		return false
	}
	for i, name := range []string{"section", "key", "value"} {
		if tbl.Cols[i].Name != name || tbl.Cols[i].Type != table.ColStr {
			return false
		}
	}
	return true
}

func getFromConfigTable(tbl *table.Table, path string) (*table.Table, bool) {
	sections, keys, values := &tbl.Cols[0], &tbl.Cols[1], &tbl.Cols[2]
	name := path[strings.LastIndexByte(path, '.')+1:]
	var inSection []int
	for r := 0; r < tbl.RowCount(); r++ {
		if sections.IsNull(r) {
			continue
		}
		section := sections.StrAt(r)
		if section == path || strings.HasPrefix(section, path+".") {
			inSection = append(inSection, r)
		}
		if keys.IsNull(r) {
			continue
		}
		full := keys.StrAt(r)
		if section != "" {
			full = section + "." + full
		}
		if full != path && !strings.HasPrefix(path, full+".") {
			continue
		}
		if values.IsNull(r) {
			return tableOfValues(name, []interface{}{nil}), true
		}
		if full == path {
			return tableOfValues(name, []interface{}{configScalar(values.StrAt(r))}), true
		}
		var rest getPath
		for _, field := range strings.Split(strings.TrimPrefix(path, full+"."), ".") {
			rest = append(rest, getPathSeg{kind: getSegField, field: field})
		}
		if matches, ok := matchJSON(values.StrAt(r), rest); ok && len(matches) > 0 {
			return tableOfValues(name, matches[:1]), true
		}
	}
	if len(inSection) > 0 {
		return tbl.Materialize(inSection), true
	}
	return nil, false
}

func configScalar(raw string) interface{} {
	trimmed := strings.TrimSpace(raw)
	if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return f
	}
	switch trimmed {
	case "":
		return ""
	case "true":
		return true
	case "false":
		return false
	default:
		return raw
	}
}
