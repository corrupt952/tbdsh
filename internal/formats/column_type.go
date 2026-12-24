package formats

import (
	"math"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type typeGuess struct {
	seen     bool
	notBool  bool
	notInt   bool
	notFloat bool
}

func (g *typeGuess) add(isBool, isInt, isFloat bool) {
	g.seen = true
	g.notBool = g.notBool || !isBool
	g.notInt = g.notInt || !isInt
	g.notFloat = g.notFloat || !isFloat
}

func (g *typeGuess) addText(b []byte) {
	g.seen = true
	if !g.notBool && !EqualFoldBool(b, true) && !EqualFoldBool(b, false) {
		g.notBool = true
	}
	if !g.notInt {
		if _, ok := ParseInt64(b); !ok {
			g.notInt = true
		}
	}
	if !g.notFloat {
		if _, ok := ParseFloat64(b); !ok {
			g.notFloat = true
		}
	}
}

func (g *typeGuess) isStr() bool {
	return g.notBool && g.notInt && g.notFloat
}

func (g *typeGuess) colType() table.ColType {
	switch {
	case !g.seen:
		return table.ColStr
	case !g.notBool:
		return table.ColBool
	case !g.notInt:
		return table.ColI64
	case !g.notFloat:
		return table.ColF64
	}
	return table.ColStr
}

func inferColType(cells []string) table.ColType {
	var g typeGuess
	for _, s := range cells {
		if s == "" {
			continue
		}
		g.addText([]byte(s))
		if g.isStr() {
			break
		}
	}
	return g.colType()
}

func pushText(col *table.Column, s string) {
	switch col.Type {
	case table.ColBool:
		col.PushBool(strings.EqualFold(s, "true"))
	case table.ColI64:
		var v int64
		var ok bool
		if col.Unit == table.UnitBytes {
			v, ok = parseTableByteSize(s)
		} else {
			var err error
			v, err = strconv.ParseInt(s, 10, 64)
			ok = err == nil
		}
		if ok {
			col.PushI64(v)
		} else {
			col.PushNull()
		}
	case table.ColF64:
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			col.PushNull()
		} else {
			col.PushF64(v)
		}
	default:
		col.PushString(s)
	}
}

func BuildTableFromColumns(header []string, colRaw [][]string) *table.Table {
	tbl := table.New()
	for ci := range header {
		col := tbl.AddCol(header[ci], inferColType(colRaw[ci]))
		for _, s := range colRaw[ci] {
			if s == "" {
				col.PushNull()
				continue
			}
			pushText(col, s)
		}
	}
	return tbl
}

func emptyStrTable(header []string) *table.Table {
	tbl := table.New()
	for _, name := range header {
		tbl.AddCol(name, table.ColStr)
	}
	return tbl
}
