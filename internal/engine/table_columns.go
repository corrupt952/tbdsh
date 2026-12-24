package engine

import "github.com/corrupt952/tbdsh/internal/table"

func appendCellCopy(dst, src *table.Column, row int) {
	if src.IsNull(row) {
		dst.PushNull()
		return
	}
	switch src.Type {
	case table.ColI64:
		dst.PushI64(src.I64[row])
	case table.ColF64:
		dst.PushF64(src.F64[row])
	case table.ColBool:
		dst.PushBool(src.Bool[row])
	case table.ColStr:
		dst.PushString(src.StrAt(row))
	}
}

func cloneColumn(src *table.Column) table.Column {
	dst := *src
	dst.I64 = append([]int64(nil), src.I64...)
	dst.F64 = append([]float64(nil), src.F64...)
	dst.Bool = append([]bool(nil), src.Bool...)
	dst.StrData = append([]byte(nil), src.StrData...)
	dst.StrOff = append([]uint32(nil), src.StrOff...)
	dst.Nulls = append([]byte(nil), src.Nulls...)
	return dst
}

func cloneTable(src *table.Table) *table.Table {
	out := &table.Table{Cols: make([]table.Column, len(src.Cols))}
	for i := range src.Cols {
		out.Cols[i] = cloneColumn(&src.Cols[i])
	}
	return out
}

func columnNamed(tbl *table.Table, name string) *table.Column {
	if ci := tbl.FindCol(name); ci >= 0 {
		return &tbl.Cols[ci]
	}
	return nil
}

func setColumn(tbl *table.Table, col table.Column) {
	if existing := columnNamed(tbl, col.Name); existing != nil {
		*existing = col
		return
	}
	tbl.Cols = append(tbl.Cols, col)
}

func columnPointers(tbl *table.Table) []*table.Column {
	cols := make([]*table.Column, len(tbl.Cols))
	for i := range tbl.Cols {
		cols[i] = &tbl.Cols[i]
	}
	return cols
}
