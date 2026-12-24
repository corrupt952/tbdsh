package engine

import (
	"fmt"
	"strconv"

	"github.com/corrupt952/tbdsh/internal/table"
)

func opTake(tbl *table.Table, args []string) (*table.Table, error) {
	limit, err := parseRowCount("take", tbl, args)
	if err != nil {
		return nil, err
	}
	n := tbl.RowCount()
	if limit > n {
		limit = n
	}
	return materializeRange(tbl, 0, limit), nil
}

func opSkip(tbl *table.Table, args []string) (*table.Table, error) {
	skip, err := parseRowCount("skip", tbl, args)
	if err != nil {
		return nil, err
	}
	n := tbl.RowCount()
	if skip > n {
		skip = n
	}
	return materializeRange(tbl, skip, n), nil
}

func parseRowCount(op string, tbl *table.Table, args []string) (int, error) {
	if tbl == nil {
		return 0, fmt.Errorf("%s: no input table", op)
	}
	if len(args) != 1 {
		return 0, fmt.Errorf("%s: expected count", op)
	}
	count, err := strconv.Atoi(args[0])
	if err != nil || count < 0 {
		return 0, fmt.Errorf("%s: invalid count %q", op, args[0])
	}
	return count, nil
}

func materializeRange(tbl *table.Table, start, end int) *table.Table {
	return tbl.Slice(start, end)
}
