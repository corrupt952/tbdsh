package engine

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

type exprFunction struct {
	arity       int
	acceptsNull bool
	apply       func(a, b value) value
}

var exprFunctions = map[string]exprFunction{
	"len":          {arity: 1, apply: func(v, _ value) value { return lengthOf(v) }},
	"lower":        {arity: 1, apply: func(v, _ value) value { return strVal(strings.ToLower(v.asString())) }},
	"upper":        {arity: 1, apply: func(v, _ value) value { return strVal(strings.ToUpper(v.asString())) }},
	"trim":         {arity: 1, apply: func(v, _ value) value { return strVal(strings.TrimSpace(v.asString())) }},
	"str":          {arity: 1, apply: func(v, _ value) value { return strVal(v.asString()) }},
	"int":          {arity: 1, apply: func(v, _ value) value { return toInt(v) }},
	"float":        {arity: 1, apply: func(v, _ value) value { return toFloat(v) }},
	"timestamp":    {arity: 1, apply: func(v, _ value) value { return toTimestamp(v) }},
	"to_timestamp": {arity: 1, apply: func(v, _ value) value { return toTimestamp(v) }},
	"duration":     {arity: 1, apply: func(v, _ value) value { return toDuration(v) }},
	"year":         {arity: 1, apply: timePart(func(t time.Time) value { return i64Val(int64(t.Year())) })},
	"month":        {arity: 1, apply: timePart(func(t time.Time) value { return i64Val(int64(t.Month())) })},
	"day":          {arity: 1, apply: timePart(func(t time.Time) value { return i64Val(int64(t.Day())) })},
	"hour":         {arity: 1, apply: timePart(func(t time.Time) value { return i64Val(int64(t.Hour())) })},
	"date":         {arity: 1, apply: timePart(func(t time.Time) value { return strVal(t.Format("2006-01-02")) })},
	"json_get":     {arity: 2, apply: jsonGet},
	"contains":     {arity: 2, apply: containsValue},
	"type":         {arity: 1, acceptsNull: true, apply: func(v, _ value) value { return strVal(valueTypeName(v)) }},
}

func (e *exprEnv) evalCall(call *syntax.CallExpr, row int) (value, error) {
	name := strings.ToLower(call.Name)
	switch name {
	case "coalesce":
		return e.evalCoalesce(call.Args, row)
	case "if":
		return e.evalIf(call.Args, row)
	}
	fn, ok := exprFunctions[name]
	if !ok {
		return nullVal(), fmt.Errorf("unknown function %q", call.Name)
	}
	if err := checkArity(name, call.Args, fn.arity); err != nil {
		return nullVal(), err
	}
	var args [2]value
	for i, arg := range call.Args {
		v, err := e.evalRow(arg, row)
		if err != nil {
			return nullVal(), err
		}
		args[i] = v
	}
	if !fn.acceptsNull {
		for _, v := range args[:fn.arity] {
			if v.kind == vkNull {
				return nullVal(), nil
			}
		}
	}
	return fn.apply(args[0], args[1]), nil
}

func checkArity(name string, args []syntax.Expr, arity int) error {
	switch {
	case len(args) == arity:
		return nil
	case arity == 1:
		return fmt.Errorf("%s() expects 1 argument", name)
	}
	return fmt.Errorf("%s() expects %d arguments", name, arity)
}

func (e *exprEnv) evalCoalesce(args []syntax.Expr, row int) (value, error) {
	for _, arg := range args {
		v, err := e.evalRow(arg, row)
		if err != nil || v.kind != vkNull {
			return v, err
		}
	}
	return nullVal(), nil
}

func (e *exprEnv) evalIf(args []syntax.Expr, row int) (value, error) {
	if err := checkArity("if", args, 3); err != nil {
		return nullVal(), err
	}
	cond, err := e.evalRow(args[0], row)
	if err != nil {
		return nullVal(), err
	}
	if cond.isTruthy() {
		return e.evalRow(args[1], row)
	}
	return e.evalRow(args[2], row)
}

func lengthOf(v value) value {
	if v.kind == vkStr {
		switch x := decodeJSONContainer(v.s).(type) {
		case []any:
			return i64Val(int64(len(x)))
		case map[string]any:
			return i64Val(int64(len(x)))
		}
	}
	return i64Val(int64(len([]rune(v.asString()))))
}

func toInt(v value) value {
	n, ok := v.asInt()
	if !ok {
		return nullVal()
	}
	return i64UnitVal(n, v.unit)
}

func toFloat(v value) value {
	f, ok := v.asFloat()
	if !ok {
		return nullVal()
	}
	return f64Val(f)
}

func toTimestamp(v value) value {
	ns, ok := asTimestampNS(v)
	if !ok {
		return nullVal()
	}
	return i64UnitVal(ns, table.UnitTimestamp)
}

func toDuration(v value) value {
	switch v.kind {
	case vkI64:
		return i64UnitVal(v.i64, table.UnitDuration)
	case vkF64:
		if ns, ok := floatToInt(v.f64); ok {
			return i64UnitVal(ns, table.UnitDuration)
		}
	case vkStr:
		if ns, ok := table.ParseDuration(v.s); ok {
			return i64UnitVal(ns, table.UnitDuration)
		}
	}
	return nullVal()
}

func timePart(part func(time.Time) value) func(a, b value) value {
	return func(v, _ value) value {
		ns, ok := asTimestampNS(v)
		if !ok {
			return nullVal()
		}
		return part(time.Unix(0, ns).UTC())
	}
}

func jsonGet(target, path value) value {
	root, ok := decodeJSON(target.asString())
	if !ok {
		return nullVal()
	}
	found, ok := jsonGetPath(root, path.asString())
	if !ok {
		return nullVal()
	}
	return jsonToValue(found)
}

func containsValue(hay, needle value) value {
	if hay.kind == vkStr {
		if list, ok := decodeJSONContainer(hay.s).([]any); ok {
			return boolVal(listContains(list, needle))
		}
	}
	return boolVal(strings.Contains(hay.asString(), needle.asString()))
}

func listContains(elems []any, needle value) bool {
	if needle.isNaN() {
		return false
	}
	for _, elem := range elems {
		v := jsonToValue(elem)
		sameType := v.kind == needle.kind || (v.isNumeric() && needle.isNumeric())
		if sameType && compareValues(v, needle) == 0 {
			return true
		}
	}
	return false
}

func asTimestampNS(v value) (int64, bool) {
	switch v.kind {
	case vkI64:
		if v.unit == table.UnitTimestamp || v.i64 == math.MinInt64 {
			return v.i64, true
		}
		return epochToNS(v.i64)
	case vkF64:
		return floatToInt(v.f64 * 1e9)
	case vkStr:
		return table.ParseTimestamp(v.s)
	}
	return 0, false
}

func epochToNS(epoch int64) (int64, bool) {
	abs := epoch
	if abs < 0 {
		abs = -abs
	}
	var perUnit int64
	switch {
	case abs >= 10_000_000_000_000_000:
		perUnit = 1
	case abs >= 10_000_000_000_000:
		perUnit = 1000
	case abs >= 10_000_000_000:
		perUnit = 1_000_000
	default:
		perUnit = 1_000_000_000
	}
	if abs > math.MaxInt64/perUnit {
		return 0, false
	}
	return epoch * perUnit, true
}
