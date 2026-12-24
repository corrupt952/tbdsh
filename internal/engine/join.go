package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type joinSpec struct {
	rightRef    string
	leftKey     string
	rightKey    string
	keepLeftRow bool
}

func parseJoinArgs(args []string) (joinSpec, error) {
	var spec joinSpec
	var words []string
	for _, a := range args {
		if a == "--left" || a == "-l" {
			spec.keepLeftRow = true
			continue
		}
		words = append(words, a)
	}
	if len(words) != 3 || !strings.EqualFold(words[1], "on") {
		return joinSpec{}, fmt.Errorf("join: usage: join <right_var_or_file> on <left_col>[=<right_col>] [--left]")
	}
	spec.rightRef = words[0]
	spec.leftKey, spec.rightKey = words[2], words[2]
	if eq := strings.IndexByte(words[2], '='); eq > 0 {
		spec.leftKey, spec.rightKey = words[2][:eq], words[2][eq+1:]
	}
	return spec, nil
}

func (s *Session) opJoin(left *table.Table, args []string) (*table.Table, error) {
	if left == nil {
		return nil, fmt.Errorf("join: no input table")
	}
	spec, err := parseJoinArgs(args)
	if err != nil {
		return nil, err
	}
	right, ok := s.lookupTableVar(strings.TrimPrefix(spec.rightRef, "$"))
	if !ok {
		right, err = s.openFileAsTable(spec.rightRef)
		if err != nil {
			return nil, fmt.Errorf("join: cannot load %q: %w", spec.rightRef, err)
		}
	}
	li := left.FindCol(spec.leftKey)
	if li < 0 {
		return nil, fmt.Errorf("join: left column %q not found", spec.leftKey)
	}
	ri := right.FindCol(spec.rightKey)
	if ri < 0 {
		return nil, fmt.Errorf("join: right column %q not found", spec.rightKey)
	}

	out, rightCols := joinSchema(left, right, spec, ri)
	rightRows := indexRowsByCell(&right.Cols[ri])
	leftKeys := &left.Cols[li]
	for row, n := 0, left.RowCount(); row < n; row++ {
		var matches []int
		if !leftKeys.IsNull(row) {
			matches = rightRows[joinKey(leftKeys, row)]
		}
		for _, match := range matches {
			appendJoinedRow(out, left, row)
			for i, c := range rightCols {
				appendCellCopy(&out.Cols[len(left.Cols)+i], c, match)
			}
		}
		if len(matches) == 0 && spec.keepLeftRow {
			appendJoinedRow(out, left, row)
			for i := range rightCols {
				out.Cols[len(left.Cols)+i].PushNull()
			}
		}
	}
	return out, nil
}

func joinSchema(left, right *table.Table, spec joinSpec, rightKeyIdx int) (*table.Table, []*table.Column) {
	out := left.CloneSchema()
	var rightCols []*table.Column
	for i := range right.Cols {
		if i == rightKeyIdx && spec.leftKey == spec.rightKey {
			continue
		}
		c := &right.Cols[i]
		name := c.Name
		if left.FindCol(name) >= 0 {
			name += "_right"
		}
		out.AddColWithUnit(name, c.Type, c.Unit)
		rightCols = append(rightCols, c)
	}
	return out, rightCols
}

func indexRowsByCell(c *table.Column) map[string][]int {
	n := c.Len()
	rows := make(map[string][]int, n)
	for r := 0; r < n; r++ {
		if !c.IsNull(r) {
			key := joinKey(c, r)
			rows[key] = append(rows[key], r)
		}
	}
	return rows
}

func joinKey(c *table.Column, row int) string {
	if c.Type == table.ColF64 && c.Unit != table.UnitTimestamp {
		if n, ok := floatToInt(c.F64[row]); ok && float64(n) == c.F64[row] {
			return strconv.FormatInt(n, 10)
		}
	}
	return c.CellRawString(row)
}

func appendJoinedRow(out, left *table.Table, row int) {
	for ci := range left.Cols {
		appendCellCopy(&out.Cols[ci], &left.Cols[ci], row)
	}
}
