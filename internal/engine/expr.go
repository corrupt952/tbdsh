package engine

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

var errStringOrdering = errors.New("cannot order a string against a number (convert it with int(s) or float(s))")

type unknownColumnError struct {
	message string
}

func (e *unknownColumnError) Error() string {
	return e.message
}

type exprEnv struct {
	tbl     *table.Table
	colMap  map[string]int
	regexes map[string]*regexp.Regexp
	sess    *Session
}

func newExprEnv(tbl *table.Table, sess *Session) *exprEnv {
	e := &exprEnv{
		tbl:     tbl,
		sess:    sess,
		regexes: make(map[string]*regexp.Regexp),
	}
	if tbl != nil {
		e.colMap = make(map[string]int, len(tbl.Cols))
		for i := range tbl.Cols {
			e.colMap[tbl.Cols[i].Name] = i
		}
	}
	return e
}

func (e *exprEnv) precompileRegexes(expr syntax.Expr) error {
	switch n := expr.(type) {
	case *syntax.BinaryExpr:
		if lit, ok := n.Right.(*syntax.LiteralExpr); ok && n.Op == "~=" && lit.Kind == syntax.LitString {
			re, err := compileExprRegex(lit.Str)
			if err != nil {
				return err
			}
			e.regexes[lit.Str] = re
		}
		if err := e.precompileRegexes(n.Left); err != nil {
			return err
		}
		return e.precompileRegexes(n.Right)
	case *syntax.UnaryExpr:
		return e.precompileRegexes(n.Right)
	case *syntax.IsNullExpr:
		return e.precompileRegexes(n.Target)
	case *syntax.CallExpr:
		for _, a := range n.Args {
			if err := e.precompileRegexes(a); err != nil {
				return err
			}
		}
	}
	return nil
}

func compileExprRegex(pattern string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("invalid regex %q: %w", pattern, err)
	}
	return re, nil
}

func (e *exprEnv) evalRow(expr syntax.Expr, row int) (value, error) {
	switch n := expr.(type) {
	case *syntax.LiteralExpr:
		return literalValue(n)
	case *syntax.IdentExpr:
		return e.identValue(n.Name, row), nil
	case *syntax.UnaryExpr:
		return e.evalUnary(n, row)
	case *syntax.IsNullExpr:
		target, err := e.evalRow(n.Target, row)
		if err != nil {
			return nullVal(), err
		}
		return boolVal((target.kind == vkNull) != n.Not), nil
	case *syntax.BinaryExpr:
		if n.Op == "and" || n.Op == "or" {
			return e.evalLogical(n, row)
		}
		l, err := e.evalRow(n.Left, row)
		if err != nil {
			return nullVal(), err
		}
		r, err := e.evalRow(n.Right, row)
		if err != nil {
			return nullVal(), err
		}
		result, err := e.evalBinary(n.Op, l, r)
		if errors.Is(err, errStringOrdering) {
			return nullVal(), fmt.Errorf("%w in %s of column %s", err, n.Op, strings.Join(identNames(n), ", "))
		}
		if err != nil && n.Op != "~=" {
			return nullVal(), operatorError(err, n.Op, n)
		}
		return result, err
	case *syntax.CallExpr:
		return e.evalCall(n, row)
	}
	return nullVal(), fmt.Errorf("unsupported expression node %T", expr)
}

func literalValue(n *syntax.LiteralExpr) (value, error) {
	switch n.Kind {
	case syntax.LitInt:
		return i64Val(n.I64), nil
	case syntax.LitFloat:
		return f64Val(n.F64), nil
	case syntax.LitString:
		return strVal(n.Str), nil
	case syntax.LitBool:
		return boolVal(n.Bool), nil
	case syntax.LitNull:
		return nullVal(), nil
	case syntax.LitBytes:
		return i64UnitVal(n.I64, table.UnitBytes), nil
	case syntax.LitDuration:
		return i64UnitVal(n.I64, table.UnitDuration), nil
	}
	return nullVal(), fmt.Errorf("unsupported literal %q", n.Raw)
}

func (e *exprEnv) identValue(name string, row int) value {
	if ci, ok := e.colMap[name]; ok && row >= 0 {
		return cellValue(&e.tbl.Cols[ci], row)
	}
	if e.sess != nil {
		if s, ok := e.sess.lookupScalarVar(strings.TrimPrefix(name, "$")); ok {
			return scalarVarValue(s)
		}
	}
	if e.tbl != nil {
		return nullVal()
	}
	return strVal(name)
}

func cellValue(c *table.Column, row int) value {
	if c.IsNull(row) {
		return nullVal()
	}
	switch c.Type {
	case table.ColI64:
		return i64UnitVal(c.I64[row], c.Unit)
	case table.ColF64:
		return value{kind: vkF64, f64: c.F64[row], unit: c.Unit}
	case table.ColBool:
		return boolVal(c.Bool[row])
	}
	return strVal(c.StrAt(row))
}

func scalarVarValue(s string) value {
	if iv, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i64Val(iv)
	}
	if fv, err := strconv.ParseFloat(s, 64); err == nil {
		return f64Val(fv)
	}
	if s == "true" || s == "false" {
		return boolVal(s == "true")
	}
	return strVal(s)
}

func (e *exprEnv) evalUnary(n *syntax.UnaryExpr, row int) (value, error) {
	v, err := e.evalRow(n.Right, row)
	if err != nil {
		return nullVal(), err
	}
	switch n.Op {
	case "not":
		return boolVal(!v.isTruthy()), nil
	case "-":
		negated, err := negateValue(v)
		if err != nil {
			return nullVal(), operatorError(err, n.Op, n)
		}
		return negated, nil
	}
	return nullVal(), fmt.Errorf("unknown unary operator %q", n.Op)
}

func (e *exprEnv) evalLogical(n *syntax.BinaryExpr, row int) (value, error) {
	l, err := e.evalRow(n.Left, row)
	if err != nil {
		return nullVal(), err
	}
	if l.isTruthy() == (n.Op == "or") {
		return boolVal(l.isTruthy()), nil
	}
	r, err := e.evalRow(n.Right, row)
	if err != nil {
		return nullVal(), err
	}
	return boolVal(r.isTruthy()), nil
}

func (e *exprEnv) evalBinary(op string, l, r value) (value, error) {
	if l.kind == vkNull || r.kind == vkNull {
		return nullVal(), nil
	}
	if cmpOp, ok := parseCompareOp(op); ok {
		return e.compare(op, cmpOp, l, r)
	}
	switch op {
	case "contains":
		return boolVal(strings.Contains(l.asString(), r.asString())), nil
	case "startswith":
		return boolVal(strings.HasPrefix(l.asString(), r.asString())), nil
	case "endswith":
		return boolVal(strings.HasSuffix(l.asString(), r.asString())), nil
	case "~=":
		return e.matchRegex(l.asString(), r.asString())
	case "+":
		return addValues(l, r)
	case "-":
		return subtractValues(l, r)
	case "*":
		return multiplyValues(l, r)
	case "/":
		return divideValues(l, r)
	case "%":
		return remainderOfValues(l, r)
	}
	return nullVal(), fmt.Errorf("unknown binary operator %q", op)
}

func (e *exprEnv) matchRegex(text, pattern string) (value, error) {
	re, ok := e.regexes[pattern]
	if !ok {
		var err error
		if re, err = compileExprRegex(pattern); err != nil {
			return nullVal(), err
		}
	}
	return boolVal(re.MatchString(text)), nil
}

func (e *exprEnv) compare(op string, cmpOp compareOp, l, r value) (value, error) {
	if _, err := combineUnits(compareUnits, l.unit, r.unit); err != nil {
		return nullVal(), err
	}
	if l.isNaN() || r.isNaN() {
		return boolVal(cmpOp.holdsUnordered()), nil
	}
	if e.tbl != nil && cmpOp.orders() && (ordersAsText(l, r) || ordersAsText(r, l)) {
		return nullVal(), errStringOrdering
	}
	return boolVal(cmpOp.holds(compareValues(l, r))), nil
}

func ordersAsText(text, number value) bool {
	if text.kind != vkStr || !number.isNumeric() {
		return false
	}
	if number.kind == vkI64 && number.unit == table.UnitTimestamp {
		_, ok := table.ParseTimestamp(text.s)
		return !ok
	}
	return true
}

func identNames(expr syntax.Expr) []string {
	var names []string
	var walk func(syntax.Expr)
	walk = func(expr syntax.Expr) {
		switch n := expr.(type) {
		case *syntax.IdentExpr:
			names = append(names, n.Name)
		case *syntax.UnaryExpr:
			walk(n.Right)
		case *syntax.IsNullExpr:
			walk(n.Target)
		case *syntax.BinaryExpr:
			walk(n.Left)
			walk(n.Right)
		case *syntax.CallExpr:
			for _, a := range n.Args {
				walk(a)
			}
		}
	}
	walk(expr)
	return names
}

func operatorError(err error, op string, expr syntax.Expr) error {
	if names := identNames(expr); len(names) > 0 {
		return fmt.Errorf("%w in %s of %s", err, op, strings.Join(names, ", "))
	}
	return fmt.Errorf("%w in %s", err, op)
}

func (e *exprEnv) checkNames(expr syntax.Expr) error {
	if e.tbl == nil || len(e.tbl.Cols) == 0 {
		return nil
	}
	for _, name := range identNames(expr) {
		if _, ok := e.colMap[name]; ok {
			continue
		}
		if e.sess != nil {
			if _, ok := e.sess.lookupScalarVar(strings.TrimPrefix(name, "$")); ok {
				continue
			}
		}
		return &unknownColumnError{fmt.Sprintf("unknown column or variable %q", name)}
	}
	return nil
}
