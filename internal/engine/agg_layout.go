package engine

import (
	"fmt"

	"github.com/corrupt952/tbdsh/internal/table"
)

type aggColumn struct {
	name string
	typ  table.ColType
	unit table.DisplayUnit
}

func (c aggColumn) isNumeric() bool {
	return c.typ == table.ColI64 || c.typ == table.ColF64
}

const rowCountInput = -1

type aggMetric struct {
	spec  aggSpec
	input int
}

type aggLayout struct {
	groups  []aggColumn
	inputs  []aggColumn
	metrics []aggMetric
}

func newAggLayout(query aggQuery, lookup func(name string) (aggColumn, bool)) (*aggLayout, error) {
	layout := &aggLayout{}
	inputOf := make(map[string]int)
	for _, spec := range query.specs {
		if spec.countsRows() {
			layout.metrics = append(layout.metrics, aggMetric{spec: spec, input: rowCountInput})
			continue
		}
		input, known := inputOf[spec.col]
		if !known {
			col, ok := lookup(spec.col)
			if !ok {
				return nil, fmt.Errorf("agg: unknown column %q", spec.col)
			}
			input = len(layout.inputs)
			inputOf[spec.col] = input
			layout.inputs = append(layout.inputs, col)
		}
		layout.metrics = append(layout.metrics, aggMetric{spec: spec, input: input})
	}
	for _, name := range query.groupBy {
		col, ok := lookup(name)
		if !ok {
			return nil, fmt.Errorf("agg: unknown group column %q", name)
		}
		layout.groups = append(layout.groups, col)
	}
	return layout, nil
}

func (l *aggLayout) inputUsedBy(input int, fns ...string) bool {
	for _, m := range l.metrics {
		for _, fn := range fns {
			if m.input == input && m.spec.fn == fn {
				return true
			}
		}
	}
	return false
}

func (l *aggLayout) metricColumn(m aggMetric) aggColumn {
	out := aggColumn{name: m.spec.alias, typ: table.ColI64}
	if m.spec.fn == "count" {
		return out
	}
	input := l.inputs[m.input]
	out.unit = input.unit
	if m.spec.fn == "avg" || m.spec.fn == "p95" || input.typ == table.ColF64 {
		out.typ = table.ColF64
	}
	return out
}
