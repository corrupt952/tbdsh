package engine

import (
	"fmt"

	"github.com/corrupt952/tbdsh/internal/table"
)

func opDistinct(tbl *table.Table, args []string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("distinct: no input table")
	}
	var keyCols []*table.Column
	if len(args) == 0 {
		keyCols = columnPointers(tbl)
	}
	for _, raw := range args {
		for _, name := range splitCommaWords(raw) {
			ci := tbl.FindCol(name)
			if ci < 0 {
				return nil, fmt.Errorf("distinct: unknown column %q", name)
			}
			keyCols = append(keyCols, &tbl.Cols[ci])
		}
	}

	keys := rowKeys{cols: keyCols}
	seen := newGroupIndex()
	var indices []int
	for r, n := 0, tbl.RowCount(); r < n; r++ {
		key := keys.at(r)
		if _, known := seen.find(key); !known {
			seen.add(key, int32(len(indices)))
			indices = append(indices, r)
		}
	}
	return tbl.Materialize(indices), nil
}
