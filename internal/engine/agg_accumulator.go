package engine

import (
	"math"
	"math/bits"
	"sort"

	"github.com/corrupt952/tbdsh/internal/table"
)

type wideSum struct {
	hi int64
	lo uint64
}

func (s *wideSum) add(v int64) {
	s.merge(wideSum{hi: v >> 63, lo: uint64(v)})
}

func (s *wideSum) merge(o wideSum) {
	lo, carry := bits.Add64(s.lo, o.lo, 0)
	s.lo = lo
	s.hi += o.hi + int64(carry)
}

func (s wideSum) fits() bool {
	return s.hi == int64(s.lo)>>63
}

func (s wideSum) float() float64 {
	if s.fits() {
		return float64(int64(s.lo))
	}
	return float64(s.hi)*0x1p64 + float64(s.lo)
}

type aggAccumulator struct {
	count    int64
	intSum   wideSum
	intMin   int64
	intMax   int64
	floatSum float64
	floatMin float64
	floatMax float64
}

func (a *aggAccumulator) addInt(v int64) {
	if a.count == 0 || v < a.intMin {
		a.intMin = v
	}
	if a.count == 0 || v > a.intMax {
		a.intMax = v
	}
	a.intSum.add(v)
	a.count++
}

func (a *aggAccumulator) addFloatRange(v float64) {
	if a.count == 0 || v < a.floatMin || math.IsNaN(v) {
		a.floatMin = v
	}
	if a.count == 0 || v > a.floatMax || math.IsNaN(v) {
		a.floatMax = v
	}
	a.count++
}

func (a *aggAccumulator) mergeExceptFloatSum(o *aggAccumulator) {
	if o.count == 0 {
		return
	}
	if a.count == 0 {
		floatSum := a.floatSum
		*a = *o
		a.floatSum = floatSum
		return
	}
	if o.intMin < a.intMin {
		a.intMin = o.intMin
	}
	if o.intMax > a.intMax {
		a.intMax = o.intMax
	}
	if o.floatMin < a.floatMin {
		a.floatMin = o.floatMin
	}
	if o.floatMax > a.floatMax {
		a.floatMax = o.floatMax
	}
	a.intSum.merge(o.intSum)
	a.count += o.count
}

func (a *aggAccumulator) pushResult(dst *table.Column, fn string, input aggColumn) {
	if fn == "count" {
		dst.PushI64(a.count)
		return
	}
	if a.count == 0 || !input.isNumeric() {
		dst.PushNull()
		return
	}
	isInt := input.typ == table.ColI64
	switch {
	case fn == "avg" && isInt:
		dst.PushF64(a.intSum.float() / float64(a.count))
	case fn == "avg":
		dst.PushF64(a.floatSum / float64(a.count))
	case fn == "sum" && isInt:
		dst.PushI64(int64(a.intSum.lo))
	case fn == "sum":
		dst.PushF64(a.floatSum)
	case fn == "min" && isInt:
		dst.PushI64(a.intMin)
	case fn == "min":
		dst.PushF64(a.floatMin)
	case fn == "max" && isInt:
		dst.PushI64(a.intMax)
	case fn == "max":
		dst.PushF64(a.floatMax)
	}
}

const addendBlockSize = 1024

type addendBlock struct {
	groups [addendBlockSize]int32
	values [addendBlockSize]float64
	used   int
}

type floatAddends struct {
	blocks []*addendBlock
}

func (a *floatAddends) push(group int32, v float64) {
	last := len(a.blocks) - 1
	if last < 0 || a.blocks[last].used == addendBlockSize {
		a.blocks = append(a.blocks, new(addendBlock))
		last++
	}
	b := a.blocks[last]
	b.groups[b.used] = group
	b.values[b.used] = v
	b.used++
}

func (a *floatAddends) addTo(accumulators []aggAccumulator, groups []int32) {
	if len(a.blocks) == 0 {
		return
	}
	if len(groups) == 1 {
		dst := groups[0]
		sum := accumulators[dst].floatSum
		for _, b := range a.blocks {
			for _, v := range b.values[:b.used] {
				sum += v
			}
		}
		accumulators[dst].floatSum = sum
		return
	}
	var sumBuf [64]float64
	var sums []float64
	if len(accumulators) <= len(sumBuf) {
		sums = sumBuf[:len(accumulators)]
	} else {
		sums = make([]float64, len(accumulators))
	}
	for i := range accumulators {
		sums[i] = accumulators[i].floatSum
	}
	for _, b := range a.blocks {
		n := b.used
		gs := b.groups[:n]
		vs := b.values[:n]
		for i := 0; i < n; i++ {
			sums[groups[gs[i]]] += vs[i]
		}
	}
	for i := range accumulators {
		accumulators[i].floatSum = sums[i]
	}
}

func pushP95(dst *table.Column, values []float64) {
	if len(values) == 0 {
		dst.PushNull()
		return
	}
	sort.Float64s(values)
	rank := int(math.Ceil(0.95 * float64(len(values))))
	dst.PushF64(values[rank-1])
}
