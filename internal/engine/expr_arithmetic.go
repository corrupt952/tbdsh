package engine

import (
	"errors"
	"fmt"
	"math"

	"github.com/corrupt952/tbdsh/internal/table"
)

var errIntegerOverflow = errors.New("integer overflow")

const compareUnits = "compare"

func combineUnits(op string, l, r table.DisplayUnit) (table.DisplayUnit, error) {
	mismatch := l != r && l != table.UnitNone && r != table.UnitNone
	switch op {
	case "+":
		if (l == table.UnitDuration && r == table.UnitTimestamp) || (l == table.UnitTimestamp && r == table.UnitDuration) {
			return table.UnitTimestamp, nil
		}
	case "-":
		if l == table.UnitTimestamp && r == table.UnitDuration {
			return table.UnitTimestamp, nil
		}
		if l == table.UnitTimestamp && r == table.UnitTimestamp {
			return table.UnitDuration, nil
		}
	case "*":
		if l != table.UnitNone && r != table.UnitNone {
			return table.UnitNone, nil
		}
		mismatch = false
	case "/":
		if r != table.UnitNone {
			return table.UnitNone, nil
		}
		return l, nil
	case "%":
		if !mismatch && l != r {
			return table.UnitNone, nil
		}
	}
	switch {
	case mismatch:
		return table.UnitNone, fmt.Errorf("cannot combine %s and %s", l, r)
	case l == table.UnitNone:
		return r, nil
	}
	return l, nil
}

func addValues(l, r value) (value, error) {
	if l.kind == vkStr || r.kind == vkStr {
		return strVal(l.asString() + r.asString()), nil
	}
	return arithmeticValue("+", l, r, addInts, func(a, b float64) float64 { return a + b })
}

func subtractValues(l, r value) (value, error) {
	return arithmeticValue("-", l, r, subtractInts, func(a, b float64) float64 { return a - b })
}

func multiplyValues(l, r value) (value, error) {
	return arithmeticValue("*", l, r, multiplyInts, func(a, b float64) float64 { return a * b })
}

func arithmeticValue(op string, l, r value, ints func(a, b int64) (int64, bool), floats func(a, b float64) float64) (value, error) {
	unit, err := combineUnits(op, l.unit, r.unit)
	if err != nil {
		return nullVal(), err
	}
	if l.kind == vkI64 && r.kind == vkI64 {
		n, ok := ints(l.i64, r.i64)
		if !ok {
			return nullVal(), errIntegerOverflow
		}
		return i64UnitVal(n, unit), nil
	}
	lf, rf, ok := floatPair(l, r)
	if !ok {
		return nullVal(), nil
	}
	return f64UnitVal(floats(lf, rf), unit), nil
}

func addInts(a, b int64) (int64, bool) {
	sum := a + b
	return sum, (a >= 0) != (b >= 0) || (sum >= 0) == (a >= 0)
}

func subtractInts(a, b int64) (int64, bool) {
	difference := a - b
	return difference, (a >= 0) == (b >= 0) || (difference >= 0) == (a >= 0)
}

func multiplyInts(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	product := a * b
	negatesMinimum := (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64)
	return product, !negatesMinimum && product/b == a
}

func divideValues(l, r value) (value, error) {
	unit, err := combineUnits("/", l.unit, r.unit)
	if err != nil {
		return nullVal(), err
	}
	lf, rf, ok := floatPair(l, r)
	if !ok || rf == 0 {
		return nullVal(), nil
	}
	return f64UnitVal(lf/rf, unit), nil
}

func remainderOfValues(l, r value) (value, error) {
	unit, err := combineUnits("%", l.unit, r.unit)
	if err != nil {
		return nullVal(), err
	}
	li, lok := l.asInt()
	ri, rok := r.asInt()
	if !lok || !rok || ri == 0 {
		return nullVal(), nil
	}
	return i64UnitVal(li%ri, unit), nil
}

func negateValue(v value) (value, error) {
	if v.kind == vkI64 {
		if v.i64 == math.MinInt64 {
			return nullVal(), errIntegerOverflow
		}
		return i64UnitVal(-v.i64, v.unit), nil
	}
	if f, ok := v.asFloat(); ok {
		return f64UnitVal(-f, v.unit), nil
	}
	return nullVal(), nil
}

func floatPair(l, r value) (lf, rf float64, ok bool) {
	lf, lok := l.asFloat()
	rf, rok := r.asFloat()
	return lf, rf, lok && rok
}
