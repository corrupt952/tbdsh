package engine

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

type compiledExprKind uint8

const (
	ceConst compiledExprKind = iota
	ceCol
	ceUnary
	ceIsNull
	ceLogical
	ceCompare
	ceBinary
	ceRegex
	ceFallback
)

type compiledExpr struct {
	kind    compiledExprKind
	orig    syntax.Expr
	val     value
	col     *table.Column
	op      string
	cmpOp   compareOp
	notNull bool
	re      *regexp.Regexp
	left    *compiledExpr
	right   *compiledExpr
}

func (e *exprEnv) compileRowExpr(expr syntax.Expr) (*compiledExpr, error) {
	switch n := expr.(type) {
	case *syntax.LiteralExpr:
		v, err := literalValue(n)
		if err != nil {
			return nil, err
		}
		return &compiledExpr{kind: ceConst, orig: expr, val: v}, nil
	case *syntax.IdentExpr:
		if ci, ok := e.colMap[n.Name]; ok {
			return &compiledExpr{kind: ceCol, orig: expr, col: &e.tbl.Cols[ci]}, nil
		}
		if e.sess != nil {
			if s, ok := e.sess.lookupScalarVar(strings.TrimPrefix(n.Name, "$")); ok {
				return &compiledExpr{kind: ceConst, orig: expr, val: scalarVarValue(s)}, nil
			}
		}
		if e.tbl != nil {
			return &compiledExpr{kind: ceConst, orig: expr, val: nullVal()}, nil
		}
		return &compiledExpr{kind: ceConst, orig: expr, val: strVal(n.Name)}, nil
	case *syntax.UnaryExpr:
		right, err := e.compileRowExpr(n.Right)
		if err != nil {
			return nil, err
		}
		return &compiledExpr{kind: ceUnary, orig: expr, op: n.Op, right: right}, nil
	case *syntax.IsNullExpr:
		target, err := e.compileRowExpr(n.Target)
		if err != nil {
			return nil, err
		}
		return &compiledExpr{kind: ceIsNull, orig: expr, left: target, notNull: n.Not}, nil
	case *syntax.BinaryExpr:
		left, err := e.compileRowExpr(n.Left)
		if err != nil {
			return nil, err
		}
		right, err := e.compileRowExpr(n.Right)
		if err != nil {
			return nil, err
		}
		if n.Op == "and" || n.Op == "or" {
			return &compiledExpr{kind: ceLogical, orig: expr, op: n.Op, left: left, right: right}, nil
		}
		if cmpOp, ok := parseCompareOp(n.Op); ok {
			return &compiledExpr{kind: ceCompare, orig: expr, op: n.Op, cmpOp: cmpOp, left: left, right: right}, nil
		}
		if n.Op == "~=" && right.kind == ceConst && right.val.kind == vkStr {
			if re, ok := e.regexes[right.val.s]; ok {
				return &compiledExpr{kind: ceRegex, orig: expr, op: n.Op, left: left, right: right, re: re}, nil
			}
		}
		return &compiledExpr{kind: ceBinary, orig: expr, op: n.Op, left: left, right: right}, nil
	default:
		return &compiledExpr{kind: ceFallback, orig: expr}, nil
	}
}

func (c *compiledExpr) eval(env *exprEnv, row int) (value, error) {
	switch c.kind {
	case ceConst:
		return c.val, nil
	case ceCol:
		return cellValue(c.col, row), nil
	case ceUnary:
		v, err := c.right.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		switch c.op {
		case "not":
			return boolVal(!v.isTruthy()), nil
		case "-":
			negated, err := negateValue(v)
			if err != nil {
				return nullVal(), operatorError(err, c.op, c.orig)
			}
			return negated, nil
		}
		return nullVal(), fmt.Errorf("unknown unary operator %q", c.op)
	case ceIsNull:
		target, err := c.left.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		return boolVal((target.kind == vkNull) != c.notNull), nil
	case ceLogical:
		l, err := c.left.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		if l.isTruthy() == (c.op == "or") {
			return boolVal(l.isTruthy()), nil
		}
		r, err := c.right.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		return boolVal(r.isTruthy()), nil
	case ceCompare:
		l, err := c.left.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		r, err := c.right.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		if l.kind == vkNull || r.kind == vkNull {
			return nullVal(), nil
		}
		res, err := env.compare(c.op, c.cmpOp, l, r)
		if errors.Is(err, errStringOrdering) {
			return nullVal(), fmt.Errorf("%w in %s of column %s", err, c.op, strings.Join(identNames(c.orig), ", "))
		}
		if err != nil {
			return nullVal(), operatorError(err, c.op, c.orig)
		}
		return res, nil
	case ceRegex:
		l, err := c.left.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		if l.kind == vkNull {
			return nullVal(), nil
		}
		return boolVal(c.re.MatchString(l.asString())), nil
	case ceBinary:
		l, err := c.left.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		r, err := c.right.eval(env, row)
		if err != nil {
			return nullVal(), err
		}
		res, err := env.evalBinary(c.op, l, r)
		if err != nil && c.op != "~=" {
			return nullVal(), operatorError(err, c.op, c.orig)
		}
		return res, err
	default:
		return env.evalRow(c.orig, row)
	}
}

func (c *compiledExpr) fastNumericDerive(name string, rows int, replaced *table.Column) (table.Column, bool, error) {
	if rows == 0 || c.kind != ceBinary {
		return table.Column{}, false, nil
	}
	if c.op != "+" && c.op != "-" && c.op != "*" && c.op != "/" {
		return table.Column{}, false, nil
	}
	lCol, lVal, lUnit, lIsFloat, lOk := numericOperand(c.left)
	rCol, rVal, rUnit, rIsFloat, rOk := numericOperand(c.right)
	if !lOk || !rOk || (lCol == nil && rCol == nil) {
		return table.Column{}, false, nil
	}
	unit, err := combineUnits(c.op, lUnit, rUnit)
	if err != nil {
		return table.Column{}, false, nil
	}

	outFloat := c.op == "/" || lIsFloat || rIsFloat
	if !outFloat {
		return deriveIntBinary(name, c.op, c.orig, lCol, lVal.i64, rCol, rVal.i64, unit, rows, replaced)
	}
	lfConst, _ := lVal.asFloat()
	rfConst, _ := rVal.asFloat()
	return deriveFloatBinary(name, c.op, lCol, lfConst, rCol, rfConst, unit, rows, replaced)
}

func numericOperand(n *compiledExpr) (col *table.Column, val value, unit table.DisplayUnit, isFloat bool, ok bool) {
	switch n.kind {
	case ceCol:
		if n.col.Type == table.ColI64 {
			return n.col, value{}, n.col.Unit, false, true
		}
		if n.col.Type == table.ColF64 {
			return n.col, value{}, n.col.Unit, true, true
		}
	case ceConst:
		if n.val.kind == vkI64 {
			return nil, n.val, n.val.unit, false, true
		}
		if n.val.kind == vkF64 {
			return nil, n.val, n.val.unit, true, true
		}
	}
	return nil, value{}, table.UnitNone, false, false
}

func allNullColumn(name string, rows int, replaced *table.Column) table.Column {
	typ, unit := table.ColStr, table.UnitNone
	if replaced != nil {
		typ, unit = replaced.Type, replaced.Unit
	}
	col := table.Column{Name: name, Type: typ, Unit: unit}
	if typ == table.ColStr {
		col.StrOff = make([]uint32, 1, rows+1)
	}
	for r := 0; r < rows; r++ {
		col.PushNull()
	}
	return col
}

func deriveIntBinary(name, op string, orig syntax.Expr, lCol *table.Column, lConst int64, rCol *table.Column, rConst int64, unit table.DisplayUnit, rows int, replaced *table.Column) (table.Column, bool, error) {
	hasNulls := (lCol != nil && lCol.HasNulls()) || (rCol != nil && rCol.HasNulls())
	out := make([]int64, rows)
	var col table.Column
	col.Name = name
	col.Type = table.ColI64
	col.Unit = unit
	col.I64 = out

	var lSlice, rSlice []int64
	if lCol != nil {
		lSlice = lCol.I64
	}
	if rCol != nil {
		rSlice = rCol.I64
	}
	anyNonNull := false
	for r := 0; r < rows; r++ {
		if hasNulls && ((lCol != nil && lCol.IsNull(r)) || (rCol != nil && rCol.IsNull(r))) {
			markColumnNull(&col, r)
			continue
		}
		lv := lConst
		if lSlice != nil {
			lv = lSlice[r]
		}
		rv := rConst
		if rSlice != nil {
			rv = rSlice[r]
		}
		var v int64
		var ok bool
		switch op {
		case "+":
			v, ok = addInts(lv, rv)
		case "-":
			v, ok = subtractInts(lv, rv)
		case "*":
			v, ok = multiplyInts(lv, rv)
		}
		if !ok {
			return table.Column{}, true, operatorError(errIntegerOverflow, op, orig)
		}
		out[r] = v
		anyNonNull = true
	}
	if !anyNonNull {
		return allNullColumn(name, rows, replaced), true, nil
	}
	return col, true, nil
}

func deriveFloatBinary(name, op string, lCol *table.Column, lConst float64, rCol *table.Column, rConst float64, unit table.DisplayUnit, rows int, replaced *table.Column) (table.Column, bool, error) {
	hasNulls := (lCol != nil && lCol.HasNulls()) || (rCol != nil && rCol.HasNulls())
	out := make([]float64, rows)
	col := table.Column{Name: name, Type: table.ColF64, Unit: unit, F64: out}
	anyNonNull := false

	if !hasNulls && rCol == nil && op == "/" && rConst != 0 {
		inv := 1.0 / rConst
		useMul := rConst > 0 && rConst <= float64(1<<52) && rConst == float64(int64(rConst)) && (int64(rConst)&(int64(rConst)-1)) == 0
		if lCol.Type == table.ColI64 {
			src := lCol.I64
			if useMul {
				for r, v := range src {
					out[r] = float64(v) * inv
				}
			} else {
				for r, v := range src {
					out[r] = float64(v) / rConst
				}
			}
		} else {
			src := lCol.F64
			if useMul {
				for r, v := range src {
					out[r] = v * inv
				}
			} else {
				for r, v := range src {
					out[r] = v / rConst
				}
			}
		}
		return col, true, nil
	}

	for r := 0; r < rows; r++ {
		if hasNulls && ((lCol != nil && lCol.IsNull(r)) || (rCol != nil && rCol.IsNull(r))) {
			markColumnNull(&col, r)
			continue
		}
		lv := lConst
		if lCol != nil {
			if lCol.Type == table.ColI64 {
				lv = float64(lCol.I64[r])
			} else {
				lv = lCol.F64[r]
			}
		}
		rv := rConst
		if rCol != nil {
			if rCol.Type == table.ColI64 {
				rv = float64(rCol.I64[r])
			} else {
				rv = rCol.F64[r]
			}
		}
		switch op {
		case "+":
			out[r] = lv + rv
		case "-":
			out[r] = lv - rv
		case "*":
			out[r] = lv * rv
		case "/":
			if rv == 0 {
				markColumnNull(&col, r)
				continue
			}
			out[r] = lv / rv
		}
		anyNonNull = true
	}
	if !anyNonNull {
		return allNullColumn(name, rows, replaced), true, nil
	}
	return col, true, nil
}

func markColumnNull(col *table.Column, row int) {
	byteIdx := row >> 3
	if len(col.Nulls) <= byteIdx {
		newLen := len(col.Nulls) * 2
		if newLen < byteIdx+1 {
			newLen = byteIdx + 16
		}
		grown := make([]byte, newLen)
		copy(grown, col.Nulls)
		col.Nulls = grown
	}
	col.Nulls[byteIdx] |= 1 << (uint(row) & 7)
}

func (c *compiledExpr) truthyRowsFast(start, end int) ([]int, bool) {
	if c.kind != ceCompare || c.left.kind != ceCol || c.right.kind != ceConst {
		return nil, false
	}
	col := c.left.col
	rv := c.right.val
	if rv.kind == vkNull {
		return nil, true
	}
	if _, err := combineUnits(compareUnits, col.Unit, rv.unit); err != nil {
		return nil, false
	}
	hasNulls := col.HasNulls()
	switch {
	case col.Type == table.ColI64 && rv.kind == vkI64:
		src := col.I64
		target := rv.i64
		var rows []int
		switch c.cmpOp {
		case opEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] == target {
					rows = append(rows, r)
				}
			}
		case opNotEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] != target {
					rows = append(rows, r)
				}
			}
		case opLess:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] < target {
					rows = append(rows, r)
				}
			}
		case opLessOrEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] <= target {
					rows = append(rows, r)
				}
			}
		case opGreater:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] > target {
					rows = append(rows, r)
				}
			}
		case opGreaterOrEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] >= target {
					rows = append(rows, r)
				}
			}
		}
		return rows, true
	case col.Type == table.ColF64 && (rv.kind == vkF64 || rv.kind == vkI64):
		target, _ := rv.asFloat()
		if rv.isNaN() {
			return nil, false
		}
		src := col.F64
		var rows []int
		switch c.cmpOp {
		case opEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] == target {
					rows = append(rows, r)
				}
			}
		case opNotEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] != target {
					rows = append(rows, r)
				}
			}
		case opLess:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] < target {
					rows = append(rows, r)
				}
			}
		case opLessOrEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] <= target {
					rows = append(rows, r)
				}
			}
		case opGreater:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] > target {
					rows = append(rows, r)
				}
			}
		case opGreaterOrEqual:
			for r := start; r < end; r++ {
				if (!hasNulls || !col.IsNull(r)) && src[r] >= target {
					rows = append(rows, r)
				}
			}
		}
		return rows, true
	}
	return nil, false
}
