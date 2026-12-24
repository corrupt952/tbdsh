package engine

import (
	"errors"
	"fmt"

	"github.com/corrupt952/tbdsh/internal/table"
)

func opTranspose(tbl *table.Table, args []string) (*table.Table, error) {
	if tbl == nil {
		return nil, errors.New("transpose: no input table")
	}
	headerRow := false
	flags := newFlagSet("transpose")
	flags.toggle(&headerRow, "--header-row")
	operands, err := flags.parse(args)
	if err != nil {
		return nil, err
	}
	if len(operands) > 0 {
		return nil, errors.New("transpose: usage: transpose [--header-row]")
	}
	if len(tbl.Cols) == 0 {
		return table.New(), nil
	}

	names := []string{"column"}
	sources := tbl.Cols
	if headerRow {
		names = headerRowNames(&tbl.Cols[0])
		sources = tbl.Cols[1:]
	} else {
		for r := 0; r < tbl.RowCount(); r++ {
			names = append(names, fmt.Sprintf("r%d", r))
		}
	}

	out := table.New()
	for _, name := range names {
		out.AddCol(name, table.ColStr)
	}
	for ci := range sources {
		src := &sources[ci]
		out.Cols[0].PushString(src.Name)
		for r := 0; r < tbl.RowCount(); r++ {
			if src.IsNull(r) {
				out.Cols[1+r].PushNull()
			} else {
				out.Cols[1+r].PushString(src.CellRawString(r))
			}
		}
	}
	return out, nil
}

func headerRowNames(header *table.Column) []string {
	names := []string{header.Name}
	used := map[string]bool{header.Name: true}
	nextSuffix := make(map[string]int)
	for r := 0; r < header.Len(); r++ {
		base := header.CellRawString(r)
		if base == "" {
			base = fmt.Sprintf("r%d", r)
		}
		name := base
		for used[name] {
			nextSuffix[base]++
			name = fmt.Sprintf("%s_%d", base, nextSuffix[base])
		}
		used[name] = true
		names = append(names, name)
	}
	return names
}
