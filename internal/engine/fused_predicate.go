package engine

import (
	"bytes"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

type fusedPredicate interface {
	holds(cells []fusedCell) bool
}

func cloneFusedPredicate(p fusedPredicate) fusedPredicate {
	if p == nil {
		return nil
	}
	switch n := p.(type) {
	case fusedAnd:
		return fusedAnd{left: cloneFusedPredicate(n.left), right: cloneFusedPredicate(n.right)}
	case fusedOr:
		return fusedOr{left: cloneFusedPredicate(n.left), right: cloneFusedPredicate(n.right)}
	case fusedNot:
		return fusedNot{inner: cloneFusedPredicate(n.inner)}
	case *fusedCompare:
		if n.left.literal == nil && n.right.literal != nil && n.right.literal.class != cellNull {
			if n.left.typ == table.ColI64 && n.right.typ == table.ColI64 {
				return &fusedCompareI64Lit{slot: n.left.slot, op: n.op, val: n.right.literal.i64}
			}
			if n.left.typ == table.ColF64 && (n.right.typ == table.ColF64 || n.right.typ == table.ColI64) {
				return &fusedCompareF64Lit{slot: n.left.slot, op: n.op, val: n.right.float(n.right.literal)}
			}
		}
		cp := *n
		if cp.left.literal != nil {
			lit := *cp.left.literal
			cp.left.literal = &lit
		}
		if cp.right.literal != nil {
			lit := *cp.right.literal
			cp.right.literal = &lit
		}
		return &cp
	case *fusedTextMatch:
		cp := *n
		if cp.left.literal != nil {
			lit := *cp.left.literal
			cp.left.literal = &lit
		}
		if cp.right.literal != nil {
			lit := *cp.right.literal
			lit.raw = copyAvoidingFalseSharing(lit.raw)
			cp.right.literal = &lit
		}
		return &cp
	}
	return p
}

type fusedCompareI64Lit struct {
	slot int
	op   compareOp
	val  int64
}

func (p *fusedCompareI64Lit) holds(cells []fusedCell) bool {
	c := &cells[p.slot]
	if c.class == cellNull {
		return false
	}
	switch p.op {
	case opEqual:
		return c.i64 == p.val
	case opNotEqual:
		return c.i64 != p.val
	case opLess:
		return c.i64 < p.val
	case opLessOrEqual:
		return c.i64 <= p.val
	case opGreater:
		return c.i64 > p.val
	case opGreaterOrEqual:
		return c.i64 >= p.val
	}
	return false
}

type fusedCompareF64Lit struct {
	slot int
	op   compareOp
	val  float64
}

func (p *fusedCompareF64Lit) holds(cells []fusedCell) bool {
	c := &cells[p.slot]
	if c.class == cellNull {
		return false
	}
	return p.op.holds(compareFloats(c.f64, p.val))
}

type fusedAnd struct{ left, right fusedPredicate }
type fusedOr struct{ left, right fusedPredicate }
type fusedNot struct{ inner fusedPredicate }
type fusedIsNull struct {
	slot int
	want bool
}

func (p fusedAnd) holds(cells []fusedCell) bool { return p.left.holds(cells) && p.right.holds(cells) }
func (p fusedOr) holds(cells []fusedCell) bool  { return p.left.holds(cells) || p.right.holds(cells) }
func (p fusedNot) holds(cells []fusedCell) bool { return !p.inner.holds(cells) }
func (p fusedIsNull) holds(cells []fusedCell) bool {
	return (cells[p.slot].class == cellNull) == p.want
}

type fusedOperand struct {
	slot    int
	typ     table.ColType
	literal *fusedCell
}

func (o *fusedOperand) cell(cells []fusedCell) *fusedCell {
	if o.literal != nil {
		return o.literal
	}
	return &cells[o.slot]
}

func (o *fusedOperand) float(c *fusedCell) float64 {
	if o.typ == table.ColI64 {
		return float64(c.i64)
	}
	return c.f64
}

func (o *fusedOperand) text(c *fusedCell) []byte {
	if o.literal != nil || o.typ == table.ColStr {
		return c.raw
	}
	return c.formatted(o.typ)
}

type fusedCompare struct {
	op          compareOp
	left, right fusedOperand
}

func (p *fusedCompare) holds(cells []fusedCell) bool {
	l, r := p.left.cell(cells), p.right.cell(cells)
	if l.class == cellNull || r.class == cellNull {
		return false
	}
	lt, rt := p.left.typ, p.right.typ
	switch {
	case lt == table.ColI64 && rt == table.ColI64:
		return p.op.holds(compareInts(l.i64, r.i64))
	case (lt == table.ColI64 || lt == table.ColF64) && (rt == table.ColI64 || rt == table.ColF64):
		return p.op.holds(compareFloats(p.left.float(l), p.right.float(r)))
	case lt == table.ColBool && rt == table.ColBool:
		return p.op.holds(compareBools(l.b, r.b))
	}
	return p.op.holds(bytes.Compare(p.left.text(l), p.right.text(r)))
}

func ordersTextAgainstNumber(predicate fusedPredicate) bool {
	switch p := predicate.(type) {
	case fusedAnd:
		return ordersTextAgainstNumber(p.left) || ordersTextAgainstNumber(p.right)
	case fusedOr:
		return ordersTextAgainstNumber(p.left) || ordersTextAgainstNumber(p.right)
	case fusedNot:
		return ordersTextAgainstNumber(p.inner)
	case *fusedCompare:
		return p.op.orders() && (p.left.isText() && p.right.isNumber() || p.right.isText() && p.left.isNumber())
	}
	return false
}

func (o *fusedOperand) isText() bool {
	return o.typ == table.ColStr && (o.literal == nil || o.literal.class != cellNull)
}

func (o *fusedOperand) isNumber() bool {
	return o.typ == table.ColI64 || o.typ == table.ColF64
}

func literalUnit(expr syntax.Expr) table.DisplayUnit {
	if negated, ok := expr.(*syntax.UnaryExpr); ok && negated.Op == "-" {
		expr = negated.Right
	}
	if literal, ok := expr.(*syntax.LiteralExpr); ok {
		switch literal.Kind {
		case syntax.LitBytes:
			return table.UnitBytes
		case syntax.LitDuration:
			return table.UnitDuration
		}
	}
	return table.UnitNone
}

type fusedTextMatch struct {
	matches     func(text, part []byte) bool
	left, right fusedOperand
}

func (p *fusedTextMatch) holds(cells []fusedCell) bool {
	l, r := p.left.cell(cells), p.right.cell(cells)
	if l.class == cellNull || r.class == cellNull {
		return false
	}
	return p.matches(p.left.text(l), p.right.text(r))
}

var fusedTextOps = map[string]func(text, part []byte) bool{
	"contains":   bytes.Contains,
	"startswith": bytes.HasPrefix,
	"endswith":   bytes.HasSuffix,
}

type fusedColumnLookup func(name string) (slot int, typ table.ColType, ok bool)

func fusedPredicateColumns(expr syntax.Expr) ([]string, bool) {
	var names []string
	_, ok := compileFusedPredicate(expr, func(name string) (int, table.ColType, bool) {
		names = append(names, name)
		return 0, table.ColStr, true
	})
	return names, ok
}

func compileFusedPredicate(expr syntax.Expr, lookup fusedColumnLookup) (fusedPredicate, bool) {
	switch n := expr.(type) {
	case *syntax.UnaryExpr:
		if n.Op != "not" {
			return nil, false
		}
		inner, ok := compileFusedPredicate(n.Right, lookup)
		return fusedNot{inner: inner}, ok
	case *syntax.IsNullExpr:
		operand, ok := compileFusedOperand(n.Target, lookup)
		if !ok || operand.literal != nil {
			return nil, false
		}
		return fusedIsNull{slot: operand.slot, want: !n.Not}, true
	case *syntax.BinaryExpr:
		return compileFusedBinary(n, lookup)
	}
	return nil, false
}

func compileFusedBinary(n *syntax.BinaryExpr, lookup fusedColumnLookup) (fusedPredicate, bool) {
	if n.Op == "and" || n.Op == "or" {
		left, okLeft := compileFusedPredicate(n.Left, lookup)
		right, okRight := compileFusedPredicate(n.Right, lookup)
		if n.Op == "and" {
			return fusedAnd{left, right}, okLeft && okRight
		}
		return fusedOr{left, right}, okLeft && okRight
	}
	left, okLeft := compileFusedOperand(n.Left, lookup)
	right, okRight := compileFusedOperand(n.Right, lookup)
	if !okLeft || !okRight {
		return nil, false
	}
	if op, ok := parseCompareOp(n.Op); ok {
		if _, err := combineUnits(compareUnits, literalUnit(n.Left), literalUnit(n.Right)); err != nil {
			return nil, false
		}
		return &fusedCompare{op: op, left: left, right: right}, true
	}
	matches, ok := fusedTextOps[n.Op]
	return &fusedTextMatch{matches: matches, left: left, right: right}, ok
}

func compileFusedOperand(expr syntax.Expr, lookup fusedColumnLookup) (fusedOperand, bool) {
	switch n := expr.(type) {
	case *syntax.IdentExpr:
		if strings.HasPrefix(n.Name, "$") {
			return fusedOperand{}, false
		}
		slot, typ, ok := lookup(n.Name)
		return fusedOperand{slot: slot, typ: typ}, ok
	case *syntax.LiteralExpr:
		return literalFusedOperand(n, 1)
	case *syntax.UnaryExpr:
		literal, ok := n.Right.(*syntax.LiteralExpr)
		if !ok || n.Op != "-" {
			return fusedOperand{}, false
		}
		return literalFusedOperand(literal, -1)
	}
	return fusedOperand{}, false
}

func literalFusedOperand(n *syntax.LiteralExpr, sign int64) (fusedOperand, bool) {
	c := &fusedCell{}
	typ := table.ColStr
	switch n.Kind {
	case syntax.LitInt, syntax.LitBytes, syntax.LitDuration:
		typ, c.class, c.i64 = table.ColI64, cellInt, sign*n.I64
	case syntax.LitFloat:
		typ, c.class, c.f64 = table.ColF64, cellFloat, float64(sign)*n.F64
	case syntax.LitBool:
		typ, c.class, c.b = table.ColBool, cellBool, n.Bool
	case syntax.LitString:
		c.class, c.raw = cellStr, []byte(n.Str)
	case syntax.LitNull:
	default:
		return fusedOperand{}, false
	}
	if sign < 0 && typ != table.ColI64 && typ != table.ColF64 {
		return fusedOperand{}, false
	}
	if typ != table.ColStr {
		c.raw = c.formatted(typ)
	}
	return fusedOperand{typ: typ, literal: c}, true
}
