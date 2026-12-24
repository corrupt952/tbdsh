package engine

import (
	"math"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type valKind uint8

const (
	vkNull valKind = iota
	vkI64
	vkF64
	vkBool
	vkStr
)

type value struct {
	kind valKind
	i64  int64
	f64  float64
	b    bool
	s    string
	unit table.DisplayUnit
}

func nullVal() value       { return value{kind: vkNull} }
func i64Val(v int64) value { return value{kind: vkI64, i64: v} }
func i64UnitVal(v int64, u table.DisplayUnit) value {
	return value{kind: vkI64, i64: v, unit: u}
}
func f64Val(v float64) value { return value{kind: vkF64, f64: v} }
func f64UnitVal(v float64, u table.DisplayUnit) value {
	return value{kind: vkF64, f64: v, unit: u}
}
func boolVal(v bool) value  { return value{kind: vkBool, b: v} }
func strVal(v string) value { return value{kind: vkStr, s: v} }

func (v value) isNumeric() bool { return v.kind == vkI64 || v.kind == vkF64 }

func (v value) asFloat() (float64, bool) {
	switch v.kind {
	case vkI64:
		return float64(v.i64), true
	case vkF64:
		return v.f64, true
	case vkBool:
		if v.b {
			return 1, true
		}
		return 0, true
	case vkStr:
		f, err := strconv.ParseFloat(strings.TrimSpace(v.s), 64)
		if err == nil {
			return f, true
		}
	}
	return 0, false
}

func (v value) asInt() (int64, bool) {
	switch v.kind {
	case vkI64:
		return v.i64, true
	case vkF64:
		return floatToInt(v.f64)
	case vkBool:
		if v.b {
			return 1, true
		}
		return 0, true
	case vkStr:
		s := strings.TrimSpace(v.s)
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return floatToInt(f)
		}
	}
	return 0, false
}

func floatToInt(f float64) (int64, bool) {
	if math.IsNaN(f) || f >= math.Ldexp(1, 63) || f < math.Ldexp(-1, 63) {
		return 0, false
	}
	return int64(f), true
}

func (v value) isNaN() bool { return v.kind == vkF64 && math.IsNaN(v.f64) }

func (v value) asString() string {
	switch v.kind {
	case vkI64:
		return strconv.FormatInt(v.i64, 10)
	case vkF64:
		return strconv.FormatFloat(v.f64, 'g', -1, 64)
	case vkBool:
		return strconv.FormatBool(v.b)
	case vkStr:
		return v.s
	}
	return ""
}

func (v value) isTruthy() bool {
	switch v.kind {
	case vkBool:
		return v.b
	case vkI64:
		return v.i64 != 0
	case vkF64:
		return v.f64 != 0 && !math.IsNaN(v.f64)
	case vkStr:
		return v.s != "" && v.s != "false" && v.s != "0"
	}
	return false
}

func compareValues(l, r value) int {
	if l.kind == vkI64 && l.unit == table.UnitTimestamp && r.kind == vkStr {
		if rns, ok := table.ParseTimestamp(r.s); ok {
			return compareInts(l.i64, rns)
		}
	}
	if r.kind == vkI64 && r.unit == table.UnitTimestamp && l.kind == vkStr {
		if lns, ok := table.ParseTimestamp(l.s); ok {
			return compareInts(lns, r.i64)
		}
	}
	if l.kind == vkI64 && r.kind == vkI64 {
		return compareInts(l.i64, r.i64)
	}
	if l.isNumeric() && r.isNumeric() {
		lf, _ := l.asFloat()
		rf, _ := r.asFloat()
		return compareFloats(lf, rf)
	}
	if l.kind == vkBool && r.kind == vkBool {
		return compareBools(l.b, r.b)
	}
	return strings.Compare(l.asString(), r.asString())
}

func valueTypeName(v value) string {
	switch v.kind {
	case vkI64, vkF64:
		switch {
		case v.unit != table.UnitNone:
			return v.unit.String()
		case v.kind == vkI64:
			return table.ColI64.String()
		}
		return table.ColF64.String()
	case vkBool:
		return table.ColBool.String()
	case vkStr:
		switch decodeJSONContainer(v.s).(type) {
		case []any:
			return "list"
		case map[string]any:
			return "record"
		}
		return table.ColStr.String()
	}
	return "null"
}
