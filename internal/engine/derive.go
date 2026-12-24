package engine

import (
	"fmt"
	"strings"
	"sync"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

func (s *Session) opDerive(tbl *table.Table, argStr string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("derive: no input table")
	}
	eq := strings.IndexByte(argStr, '=')
	if eq < 0 {
		return nil, fmt.Errorf("derive: expected <col> = <expr>")
	}
	colName := strings.TrimSpace(argStr[:eq])
	exprStr := strings.TrimSpace(argStr[eq+1:])
	if colName == "" || exprStr == "" {
		return nil, fmt.Errorf("derive: expected <col> = <expr>")
	}
	col, err := s.evalColumn(tbl, colName, exprStr, nil, false)
	if err != nil {
		return nil, fmt.Errorf("derive: column %q: %w", colName, err)
	}
	out := cloneTable(tbl)
	setColumn(out, col)
	return out, nil
}

func (s *Session) prepareRowExpr(tbl *table.Table, exprStr string) (*exprEnv, syntax.Expr, error) {
	expr, err := syntax.ParseExpr(exprStr)
	if err != nil {
		return nil, nil, err
	}
	env := newExprEnv(tbl, s)
	if err := env.checkNames(expr); err != nil {
		return nil, nil, err
	}
	if err := env.precompileRegexes(expr); err != nil {
		return nil, nil, err
	}
	return env, expr, nil
}

func (s *Session) evalColumn(tbl *table.Table, colName, exprStr string, replaced *table.Column, checkReplacedUnit bool) (table.Column, error) {
	env, expr, err := s.prepareRowExpr(tbl, exprStr)
	if err != nil {
		return table.Column{}, err
	}
	if checkReplacedUnit && replaced != nil && !keepsColumnUnit(expr) {
		unitless := *replaced
		unitless.Unit = table.UnitNone
		replaced = &unitless
	}
	compiled, err := env.compileRowExpr(expr)
	if err != nil {
		return table.Column{}, err
	}
	n := tbl.RowCount()
	if col, ok, err := compiled.fastNumericDerive(colName, n, replaced); ok {
		return col, err
	}
	vals := make([]value, n)
	if n >= parallelWhereThreshold {
		workers := whereWorkers()
		errs := make([]error, workers)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func(w int) {
				defer wg.Done()
				start, end := n*w/workers, n*(w+1)/workers
				for r := start; r < end; r++ {
					v, err := compiled.eval(env, r)
					if err != nil {
						errs[w] = err
						return
					}
					vals[r] = v
				}
			}(w)
		}
		wg.Wait()
		for _, werr := range errs {
			if werr != nil {
				return table.Column{}, werr
			}
		}
	} else {
		for r := range vals {
			if vals[r], err = compiled.eval(env, r); err != nil {
				return table.Column{}, err
			}
		}
	}
	return columnFromValues(colName, vals, replaced), nil
}

func keepsColumnUnit(expr syntax.Expr) bool {
	call, ok := expr.(*syntax.CallExpr)
	if !ok {
		return true
	}
	switch strings.ToLower(call.Name) {
	case "int", "float", "coalesce", "if":
		return true
	}
	return false
}

func columnFromValues(name string, vals []value, replaced *table.Column) table.Column {
	typ, unit := typeOfValues(vals, replaced)
	col := table.Column{Name: name, Type: typ, Unit: unit}
	switch typ {
	case table.ColI64:
		col.I64 = make([]int64, 0, len(vals))
	case table.ColF64:
		col.F64 = make([]float64, 0, len(vals))
	case table.ColBool:
		col.Bool = make([]bool, 0, len(vals))
	case table.ColStr:
		col.StrOff = make([]uint32, 1, len(vals)+1)
	}
	for _, v := range vals {
		pushValue(&col, v)
	}
	return col
}

func typeOfValues(vals []value, replaced *table.Column) (table.ColType, table.DisplayUnit) {
	var seen [vkStr + 1]bool
	var units unitSet
	for _, v := range vals {
		seen[v.kind] = true
		if v.isNumeric() {
			units.add(v.unit)
		}
	}
	if units.empty() && replaced != nil {
		units.add(replaced.Unit)
	}
	unit := units.common()
	switch {
	case seen[vkStr]:
		return table.ColStr, table.UnitNone
	case seen[vkF64]:
		return table.ColF64, unit
	case seen[vkI64]:
		return table.ColI64, unit
	case seen[vkBool]:
		return table.ColBool, table.UnitNone
	case replaced != nil:
		return replaced.Type, replaced.Unit
	}
	return table.ColStr, table.UnitNone
}

type unitSet struct {
	first table.DisplayUnit
	mixed bool
}

func (u *unitSet) add(unit table.DisplayUnit) {
	switch {
	case unit == table.UnitNone:
	case u.first == table.UnitNone:
		u.first = unit
	case u.first != unit:
		u.mixed = true
	}
}

func (u unitSet) empty() bool { return u.first == table.UnitNone }

func (u unitSet) common() table.DisplayUnit {
	if u.mixed {
		return table.UnitNone
	}
	return u.first
}

func pushValue(col *table.Column, v value) {
	if v.kind == vkNull {
		col.PushNull()
		return
	}
	switch col.Type {
	case table.ColI64:
		if iv, ok := v.asInt(); ok {
			col.PushI64(iv)
			return
		}
	case table.ColF64:
		if fv, ok := v.asFloat(); ok {
			col.PushF64(fv)
			return
		}
	case table.ColBool:
		col.PushBool(v.isTruthy())
		return
	case table.ColStr:
		col.PushString(v.asString())
		return
	}
	col.PushNull()
}
