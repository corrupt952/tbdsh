package engine

import "github.com/corrupt952/tbdsh/internal/table"

type columnSpec struct {
	name string
	typ  table.ColType
	unit table.DisplayUnit
}

func (c columnSpec) hint() string {
	if c.unit == table.UnitNone {
		return c.typ.String()
	}
	return c.typ.String() + " [" + c.unit.String() + "]"
}

type rowColumn[T any] struct {
	columnSpec
	push func(dst *table.Column, row T)
}

type rowSchema[T any] []rowColumn[T]

func (r rowSchema[T]) columns() []columnSpec {
	specs := make([]columnSpec, len(r))
	for i := range r {
		specs[i] = r[i].columnSpec
	}
	return specs
}

func (r rowSchema[T]) build(rows []T) *table.Table {
	tbl := table.New()
	for _, col := range r {
		dst := tbl.AddColWithUnit(col.name, col.typ, col.unit)
		for _, row := range rows {
			col.push(dst, row)
		}
	}
	return tbl
}

func strColumn[T any](name string, get func(T) string) rowColumn[T] {
	return rowColumn[T]{
		columnSpec: columnSpec{name: name, typ: table.ColStr},
		push:       func(dst *table.Column, row T) { dst.PushString(get(row)) },
	}
}

func i64Column[T any](name string, unit table.DisplayUnit, get func(T) int64) rowColumn[T] {
	return rowColumn[T]{
		columnSpec: columnSpec{name: name, typ: table.ColI64, unit: unit},
		push:       func(dst *table.Column, row T) { dst.PushI64(get(row)) },
	}
}

func optionalI64Column[T any](name string, unit table.DisplayUnit, get func(T) (int64, bool)) rowColumn[T] {
	return rowColumn[T]{
		columnSpec: columnSpec{name: name, typ: table.ColI64, unit: unit},
		push: func(dst *table.Column, row T) {
			if v, known := get(row); known {
				dst.PushI64(v)
			} else {
				dst.PushNull()
			}
		},
	}
}

func f64Column[T any](name string, get func(T) float64) rowColumn[T] {
	return rowColumn[T]{
		columnSpec: columnSpec{name: name, typ: table.ColF64},
		push:       func(dst *table.Column, row T) { dst.PushF64(get(row)) },
	}
}

func boolColumn[T any](name string, get func(T) bool) rowColumn[T] {
	return rowColumn[T]{
		columnSpec: columnSpec{name: name, typ: table.ColBool},
		push:       func(dst *table.Column, row T) { dst.PushBool(get(row)) },
	}
}
