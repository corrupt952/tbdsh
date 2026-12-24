package engine

import (
	"fmt"

	"github.com/corrupt952/tbdsh/internal/table"
)

type aggState struct {
	layout            *aggLayout
	groupKeys         *table.Table
	index             groupIndex
	rowCounts         []int64
	accumulators      [][]aggAccumulator
	samples           [][][]float64
	addendsInRowOrder []floatAddends
}

func newAggState(layout *aggLayout) *aggState {
	st := &aggState{
		layout:       layout,
		groupKeys:    table.New(),
		index:        newGroupIndex(),
		accumulators: make([][]aggAccumulator, len(layout.inputs)),
		samples:      make([][][]float64, len(layout.inputs)),
	}
	for _, g := range layout.groups {
		st.groupKeys.AddColWithUnit(g.name, g.typ, g.unit)
	}
	if len(layout.groups) == 0 {
		st.addGroup(groupKey{})
	}
	return st
}

func newPartialAggState(layout *aggLayout) *aggState {
	st := newAggState(layout)
	st.addendsInRowOrder = make([]floatAddends, len(layout.inputs))
	return st
}

func (st *aggState) addGroup(key groupKey) int32 {
	group := int32(len(st.rowCounts))
	st.index.add(key, group)
	st.rowCounts = append(st.rowCounts, 0)
	for input := range st.accumulators {
		st.accumulators[input] = append(st.accumulators[input], aggAccumulator{})
	}
	return group
}

func (st *aggState) groupsOfRows(cols []*table.Column, rows int) []int32 {
	groups := make([]int32, rows)
	if len(cols) == 0 {
		return groups
	}
	keys := rowKeys{cols: cols}
	for r := range groups {
		key := keys.at(r)
		group, known := st.index.find(key)
		if !known {
			group = st.addGroup(key)
			for i, c := range cols {
				appendCellCopy(&st.groupKeys.Cols[i], c, r)
			}
		}
		groups[r] = group
	}
	return groups
}

func (st *aggState) addColumn(input int, src *table.Column, groups []int32) {
	accumulators := st.accumulators[input]
	hasNulls := src.HasNulls()
	for r, group := range groups {
		if hasNulls && src.IsNull(r) {
			continue
		}
		acc := &accumulators[group]
		switch src.Type {
		case table.ColI64:
			acc.addInt(src.I64[r])
		case table.ColF64:
			acc.addFloatRange(src.F64[r])
			acc.floatSum += src.F64[r]
		default:
			acc.count++
		}
	}
	if st.layout.inputUsedBy(input, "p95") {
		st.collectSamples(input, src, groups)
	}
}

func (st *aggState) collectSamples(input int, src *table.Column, groups []int32) {
	samples := make([][]float64, len(st.rowCounts))
	for r, group := range groups {
		if src.IsNull(r) {
			continue
		}
		switch src.Type {
		case table.ColI64:
			samples[group] = append(samples[group], float64(src.I64[r]))
		case table.ColF64:
			samples[group] = append(samples[group], src.F64[r])
		}
	}
	st.samples[input] = samples
}

func (st *aggState) merge(partial *aggState) {
	groups := st.groupsOfRows(columnPointers(partial.groupKeys), len(partial.rowCounts))
	for from, into := range groups {
		st.rowCounts[into] += partial.rowCounts[from]
	}
	for input, accumulators := range st.accumulators {
		for from, into := range groups {
			accumulators[into].mergeExceptFloatSum(&partial.accumulators[input][from])
		}
		partial.addendsInRowOrder[input].addTo(accumulators, groups)
	}
}

func (st *aggState) checkSums() error {
	for _, m := range st.layout.metrics {
		if m.input == rowCountInput || m.spec.fn != "sum" || st.layout.inputs[m.input].typ != table.ColI64 {
			continue
		}
		for _, acc := range st.accumulators[m.input] {
			if !acc.intSum.fits() {
				return fmt.Errorf("agg: integer overflow in sum(%s)", st.layout.inputs[m.input].name)
			}
		}
	}
	return nil
}

func (st *aggState) table() *table.Table {
	out := st.groupKeys
	for _, m := range st.layout.metrics {
		col := st.layout.metricColumn(m)
		dst := out.AddColWithUnit(col.name, col.typ, col.unit)
		for group := range st.rowCounts {
			switch {
			case m.input == rowCountInput:
				dst.PushI64(st.rowCounts[group])
			case m.spec.fn == "p95":
				pushP95(dst, st.samples[m.input][group])
			default:
				st.accumulators[m.input][group].pushResult(dst, m.spec.fn, st.layout.inputs[m.input])
			}
		}
	}
	return out
}
