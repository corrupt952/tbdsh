package engine

import (
	"fmt"

	"github.com/corrupt952/tbdsh/internal/table"
)

func opAgg(tbl *table.Table, raw string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("agg: no input table")
	}
	query, err := parseAggQuery(raw)
	if err != nil {
		return nil, err
	}
	layout, err := newAggLayout(query, func(name string) (aggColumn, bool) {
		c := columnNamed(tbl, name)
		if c == nil {
			return aggColumn{}, false
		}
		return aggColumn{name: c.Name, typ: c.Type, unit: c.Unit}, true
	})
	if err != nil {
		return nil, err
	}

	groupCols := make([]*table.Column, len(layout.groups))
	for i, g := range layout.groups {
		groupCols[i] = columnNamed(tbl, g.name)
	}
	st := newAggState(layout)
	groups := st.groupsOfRows(groupCols, tbl.RowCount())
	for _, group := range groups {
		st.rowCounts[group]++
	}
	for i, input := range layout.inputs {
		st.addColumn(i, columnNamed(tbl, input.name), groups)
	}
	if err := st.checkSums(); err != nil {
		return nil, err
	}
	return st.table(), nil
}
