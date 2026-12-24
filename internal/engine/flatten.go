package engine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

const maxFlattenRows = 1_000_000

func opFlatten(tbl *table.Table, args []string) (*table.Table, error) {
	return flattenColumn("flatten", tbl, args)
}

func opUnnest(tbl *table.Table, args []string) (*table.Table, error) {
	return flattenColumn("unnest", tbl, args)
}

func flattenColumn(command string, tbl *table.Table, args []string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("%s: no input table", command)
	}
	keepEmpty := false
	flags := newFlagSet(command)
	flags.toggle(&keepEmpty, "--keep-empty")
	names, err := flags.parse(args)
	if err != nil {
		return nil, err
	}
	if len(names) > 1 {
		return nil, fmt.Errorf("%s: usage: %s <col> [--keep-empty]", command, command)
	}
	var target int
	switch {
	case len(names) > 0:
		if target = tbl.FindCol(names[0]); target < 0 {
			return nil, fmt.Errorf("%s: unknown column %q", command, names[0])
		}
	case command == "unnest":
		return nil, errors.New("unnest: usage: unnest <col> [--keep-empty]")
	default:
		if target = firstListColumn(tbl); target < 0 {
			return cloneTable(tbl), nil
		}
	}
	if tbl.Cols[target].Type != table.ColStr {
		return withoutNullRows(tbl, target, keepEmpty), nil
	}
	return flattenStrings(command, tbl, target, keepEmpty)
}

func looksLikeJSONArray(cell string) bool {
	return strings.HasPrefix(cell, "[") && strings.HasSuffix(cell, "]")
}

func firstListColumn(tbl *table.Table) int {
	for ci := range tbl.Cols {
		col := &tbl.Cols[ci]
		if col.Type != table.ColStr {
			continue
		}
		for r := 0; r < tbl.RowCount(); r++ {
			if col.IsNull(r) {
				continue
			}
			cell := strings.TrimSpace(col.StrAt(r))
			if looksLikeJSONArray(cell) || strings.ContainsRune(cell, '\n') {
				return ci
			}
		}
	}
	return -1
}

func withoutNullRows(tbl *table.Table, target int, keepNull bool) *table.Table {
	var rows []int
	for r := 0; r < tbl.RowCount(); r++ {
		if keepNull || !tbl.Cols[target].IsNull(r) {
			rows = append(rows, r)
		}
	}
	return tbl.Materialize(rows)
}

type flatCell struct {
	text   string
	isNull bool
}

func flattenStrings(command string, tbl *table.Table, target int, keepEmpty bool) (*table.Table, error) {
	src := &tbl.Cols[target]
	flat := table.Column{Name: src.Name, Type: table.ColStr, StrOff: []uint32{0}}
	var rows []int
	for r := 0; r < tbl.RowCount(); r++ {
		var cells []flatCell
		if !src.IsNull(r) {
			cells = flattenCell(src.StrAt(r))
		}
		if len(cells) == 0 && keepEmpty {
			cells = []flatCell{{isNull: true}}
		}
		if len(rows)+len(cells) > maxFlattenRows {
			return nil, fmt.Errorf("%s: output exceeds maximum row limit (%d)", command, maxFlattenRows)
		}
		for _, cell := range cells {
			rows = append(rows, r)
			if cell.isNull {
				flat.PushNull()
			} else {
				flat.PushString(cell.text)
			}
		}
	}
	out := tbl.Materialize(rows)
	out.Cols[target] = flat
	return out, nil
}

func flattenCell(cell string) []flatCell {
	if trimmed := strings.TrimSpace(cell); looksLikeJSONArray(trimmed) {
		decoded, _ := decodeJSON(trimmed)
		if elems, ok := decoded.([]interface{}); ok {
			cells := make([]flatCell, len(elems))
			for i, elem := range elems {
				cells[i] = flatCell{text: formatJSONScalar(elem), isNull: elem == nil}
			}
			return cells
		}
	}
	if !strings.ContainsRune(cell, '\n') {
		return []flatCell{{text: cell}}
	}
	var cells []flatCell
	for _, line := range strings.Split(cell, "\n") {
		if line = strings.TrimSuffix(line, "\r"); line != "" {
			cells = append(cells, flatCell{text: line})
		}
	}
	return cells
}
