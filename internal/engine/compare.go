package engine

import "math"

type compareOp uint8

const (
	opEqual compareOp = iota
	opNotEqual
	opLess
	opLessOrEqual
	opGreater
	opGreaterOrEqual
)

func parseCompareOp(op string) (compareOp, bool) {
	switch op {
	case "==":
		return opEqual, true
	case "!=":
		return opNotEqual, true
	case "<":
		return opLess, true
	case "<=":
		return opLessOrEqual, true
	case ">":
		return opGreater, true
	case ">=":
		return opGreaterOrEqual, true
	}
	return 0, false
}

func (op compareOp) holds(cmp int) bool {
	switch op {
	case opEqual:
		return cmp == 0
	case opNotEqual:
		return cmp != 0
	case opLess:
		return cmp < 0
	case opLessOrEqual:
		return cmp <= 0
	case opGreater:
		return cmp > 0
	}
	return cmp >= 0
}

func compareInts(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (op compareOp) orders() bool {
	return op != opEqual && op != opNotEqual
}

func (op compareOp) holdsUnordered() bool {
	return op == opNotEqual
}

func compareFloats(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	case a == b:
		return 0
	}
	return compareBools(math.IsNaN(b), math.IsNaN(a))
}

func compareBools(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}
