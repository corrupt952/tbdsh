package engine

import "github.com/corrupt952/tbdsh/internal/table"

type fusedRowSink struct {
	rows *table.Table
}

func newFusedRowSink(names []string, types []table.ColType) *fusedRowSink {
	rows := table.New()
	for i, name := range names {
		rows.AddCol(name, types[i])
	}
	return &fusedRowSink{rows: rows}
}

func (s *fusedRowSink) add(cells []fusedCell) {
	for i := range s.rows.Cols {
		cells[i].push(&s.rows.Cols[i])
	}
}

func (s *fusedRowSink) merge(partial fusedSink) error {
	return s.rows.AppendTable(partial.(*fusedRowSink).rows)
}

func (s *fusedRowSink) table() *table.Table { return s.rows }

type fusedAggLayout struct {
	*aggLayout
	groupSlots []int
	inputSlots []int
	sumsFloats []bool
}

func newFusedAggLayout(query *aggQuery, lookup fusedColumnLookup) (*fusedAggLayout, bool) {
	layout, err := newAggLayout(*query, func(name string) (aggColumn, bool) {
		_, typ, ok := lookup(name)
		return aggColumn{name: name, typ: typ}, ok
	})
	if err != nil {
		return nil, false
	}
	out := &fusedAggLayout{aggLayout: layout}
	for _, g := range layout.groups {
		slot, _, _ := lookup(g.name)
		out.groupSlots = append(out.groupSlots, slot)
	}
	for i, input := range layout.inputs {
		slot, _, _ := lookup(input.name)
		out.inputSlots = append(out.inputSlots, slot)
		out.sumsFloats = append(out.sumsFloats, input.typ == table.ColF64 && layout.inputUsedBy(i, "sum", "avg"))
	}
	return out, true
}

func (l *fusedAggLayout) copyAvoidingFalseSharing() *fusedAggLayout {
	return &fusedAggLayout{
		aggLayout: &aggLayout{
			groups:  copyAvoidingFalseSharing(l.groups),
			inputs:  copyAvoidingFalseSharing(l.inputs),
			metrics: l.metrics,
		},
		groupSlots: copyAvoidingFalseSharing(l.groupSlots),
		inputSlots: copyAvoidingFalseSharing(l.inputSlots),
		sumsFloats: copyAvoidingFalseSharing(l.sumsFloats),
	}
}

type fusedAggSink struct {
	layout *fusedAggLayout
	state  *aggState
	key    []byte
}

func newFusedAggSink(layout *fusedAggLayout, partial bool) *fusedAggSink {
	if partial {
		layout = layout.copyAvoidingFalseSharing()
		return &fusedAggSink{layout: layout, state: newPartialAggState(layout.aggLayout)}
	}
	return &fusedAggSink{layout: layout, state: newAggState(layout.aggLayout)}
}

func (s *fusedAggSink) add(cells []fusedCell) {
	st := s.state
	group := s.groupOf(cells)
	st.rowCounts[group]++
	for input, slot := range s.layout.inputSlots {
		c := &cells[slot]
		if c.class == cellNull {
			continue
		}
		acc := &st.accumulators[input][group]
		switch s.layout.inputs[input].typ {
		case table.ColI64:
			acc.addInt(c.i64)
		case table.ColF64:
			acc.addFloatRange(c.f64)
			if s.layout.sumsFloats[input] {
				st.addendsInRowOrder[input].push(group, c.f64)
			}
		default:
			acc.count++
		}
	}
}

func (s *fusedAggSink) groupOf(cells []fusedCell) int32 {
	if len(s.layout.groupSlots) == 0 {
		return 0
	}
	key := s.keyOf(cells)
	group, known := s.state.index.find(key)
	if !known {
		group = s.state.addGroup(key)
		for i, slot := range s.layout.groupSlots {
			cells[slot].push(&s.state.groupKeys.Cols[i])
		}
	}
	return group
}

func (s *fusedAggSink) keyOf(cells []fusedCell) groupKey {
	if len(s.layout.groupSlots) == 1 {
		c := &cells[s.layout.groupSlots[0]]
		if c.class != cellNull {
			switch s.layout.groups[0].typ {
			case table.ColI64:
				return groupKey{kind: intKey, i64: c.i64}
			case table.ColStr:
				return groupKey{kind: textKey, bytes: c.raw}
			}
		}
	}
	s.key = s.key[:0]
	for i, slot := range s.layout.groupSlots {
		s.key = cells[slot].appendKey(s.key, s.layout.groups[i].typ)
	}
	return groupKey{bytes: s.key}
}

func (s *fusedAggSink) merge(partial fusedSink) error {
	s.state.merge(partial.(*fusedAggSink).state)
	return nil
}

func (s *fusedAggSink) table() *table.Table { return s.state.table() }
