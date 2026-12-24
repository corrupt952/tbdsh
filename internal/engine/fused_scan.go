package engine

import (
	"bytes"
	"context"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	byteOrderMark  = "\ufeff"
	typeSampleRows = 256
	maxFusedPasses = 2
)

type fusedSchema struct {
	columns  *fusedColumns
	observed []classSet
}

func (p *fusedPlan) run(ctx context.Context) (*table.Table, bool) {
	input, err := openFusedInput(p.path, p.limits)
	if err != nil {
		return nil, false
	}
	defer input.close()
	head, err := input.head()
	if err != nil || bytes.HasPrefix(head, []byte(byteOrderMark)) {
		return nil, false
	}
	header, bodyStart, ok := p.format.readHeader(head)
	if !ok {
		return nil, false
	}
	unsampled, ok := p.unsampledSchema(header)
	if !ok {
		return nil, false
	}

	survey := &fusedPass{plan: p, header: header, schema: unsampled}
	sample := survey.scan(head[bodyStart:], typeSampleRows)
	if !sample.supported || sample.rows == 0 {
		return nil, false
	}
	schema := sample.schema
	for i := 0; i < maxFusedPasses; i++ {
		pass := p.newPass(header, schema)
		if i > 0 && pass.newSink == nil {
			return nil, false
		}
		chunks, err := input.chunksFrom(bodyStart)
		if err != nil {
			return nil, false
		}
		total, ok := pass.run(ctx, chunks)
		if !ok {
			return nil, false
		}
		if total.sink != nil {
			if agg, ok := total.sink.(*fusedAggSink); ok && agg.state.checkSums() != nil {
				return nil, false
			}
			return total.sink.table(), p.matchesRegular(total, sample.schema.observed)
		}
		schema = total.schema
	}
	return nil, false
}

func (p *fusedPlan) unsampledSchema(header []string) (fusedSchema, bool) {
	if header == nil {
		if p.agg == nil {
			return fusedSchema{columns: newFusedColumns(nil, true)}, true
		}
		return fusedSchema{columns: newFusedColumns(p.aggColumns(), false)}, true
	}
	occurrences := make(map[string]int, len(header))
	for _, name := range header {
		occurrences[name]++
	}
	wanted := header
	if p.agg != nil {
		wanted = p.aggColumns()
	}
	for _, name := range wanted {
		if occurrences[name] != 1 {
			return fusedSchema{}, false
		}
	}
	schema := fusedSchema{columns: newFusedColumns(wanted, false)}
	for range schema.columns.names {
		schema.observed = append(schema.observed, sawColumn)
	}
	return schema, true
}

func (p *fusedPlan) matchesRegular(total *fusedPartial, sampled []classSet) bool {
	for _, seen := range total.schema.observed {
		if seen&sawColumn == 0 {
			return false
		}
	}
	return total.hasColumns && p.format.matchesRegularTypes(total.rows, sampled, total.schema.observed)
}

type fusedSink interface {
	add(cells []fusedCell)
	merge(partial fusedSink) error
	table() *table.Table
}

type fusedPass struct {
	plan      *fusedPlan
	header    []string
	schema    fusedSchema
	types     []table.ColType
	predicate fusedPredicate
	newSink   func(partial bool) fusedSink
}

func (p *fusedPlan) newPass(header []string, schema fusedSchema) *fusedPass {
	pass := &fusedPass{plan: p, header: header, schema: schema}
	for _, seen := range schema.observed {
		pass.types = append(pass.types, seen.colType())
	}
	lookup := func(name string) (int, table.ColType, bool) {
		slot, known := schema.columns.index[name]
		if !known {
			return 0, table.ColStr, false
		}
		return slot, pass.types[slot], true
	}
	if p.where != nil {
		predicate, ok := compileFusedPredicate(p.where, lookup)
		ok = ok && !ordersTextAgainstNumber(predicate)
		if !ok {
			return pass
		}
		pass.predicate = predicate
	}
	if p.agg == nil {
		pass.newSink = func(bool) fusedSink { return newFusedRowSink(schema.columns.names, pass.types) }
	} else if layout, ok := newFusedAggLayout(p.agg, lookup); ok {
		pass.newSink = func(partial bool) fusedSink { return newFusedAggSink(layout, partial) }
	}
	return pass
}

type fusedPartial struct {
	supported  bool
	hasColumns bool
	rows       int
	schema     fusedSchema
	sink       fusedSink
}

func (p *fusedPass) newPartial(partial bool) *fusedPartial {
	out := &fusedPartial{supported: true, schema: fusedSchema{
		columns:  p.schema.columns.clone(),
		observed: make([]classSet, len(p.schema.columns.names)),
	}}
	copy(out.schema.observed, p.schema.observed)
	if p.newSink != nil {
		out.sink = p.newSink(partial)
	}
	return out
}

func (p *fusedPass) run(ctx context.Context, chunks lineChunks) (*fusedPartial, bool) {
	total := p.newPartial(false)
	err := scanChunksInOrder(chunks, func(chunk []byte) *fusedPartial {
		return p.scan(chunk, 0)
	}, func(partial *fusedPartial) bool {
		return ctx.Err() == nil && total.merge(partial)
	})
	return total, err == nil && ctx.Err() == nil && total.supported
}

func (t *fusedPartial) merge(o *fusedPartial) bool {
	t.supported = t.supported && o.supported
	if !t.supported {
		return false
	}
	t.rows += o.rows
	t.hasColumns = t.hasColumns || o.hasColumns
	for slot, name := range o.schema.columns.names {
		into, known := t.schema.columns.index[name]
		if !known {
			into = t.schema.columns.add(name)
			t.schema.observed = append(t.schema.observed, 0)
		}
		t.schema.observed[into] |= o.schema.observed[slot]
	}
	if t.sink == nil || o.sink == nil {
		t.sink = nil
	} else if err := t.sink.merge(o.sink); err != nil {
		t.supported = false
	}
	return t.supported
}

func (p *fusedPass) scan(chunk []byte, maxRows int) *fusedPartial {
	out := p.newPartial(true)
	if !p.plan.format.acceptsChunk(chunk) {
		out.supported = false
		return out
	}
	reader := p.plan.format.newRowReader(p.header, out.schema.columns)
	row := newFusedRow(len(out.schema.columns.names))
	types := copyAvoidingFalseSharing(p.types)
	predicate := cloneFusedPredicate(p.predicate)
	allSeenValue := len(types) > 0 && len(types) == len(out.schema.observed)
	if allSeenValue {
		for _, seen := range out.schema.observed {
			if seen&sawValue == 0 {
				allSeenValue = false
				break
			}
		}
	}
	for len(chunk) > 0 && (maxRows == 0 || out.rows < maxRows) {
		line := chunk
		if nl := bytes.IndexByte(chunk, '\n'); nl >= 0 {
			line, chunk = chunk[:nl], chunk[nl+1:]
		} else {
			chunk = nil
		}
		row.reset()
		switch reader.readRow(line, row) {
		case rowUnsupported:
			out.supported = false
			return out
		case rowSkipped:
			continue
		case rowRead:
			out.hasColumns = true
		}
		out.rows++
		if out.sink != nil {
			var converted bool
			if allSeenValue {
				converted = out.convertRowKnown(row, types)
			} else {
				converted = out.convertRow(row, types)
			}
			if !converted {
				out.sink = nil
			}
		}
		if out.sink == nil {
			out.observeRow(row)
			continue
		}
		if predicate == nil || predicate.holds(row.cells) {
			out.sink.add(row.cells)
		}
	}
	return out
}

func (t *fusedPartial) convertRowKnown(row *fusedRow, types []table.ColType) bool {
	observed := t.schema.observed
	cells := row.cells
	for _, slot := range row.filled {
		if slot >= len(types) {
			return false
		}
		c := &cells[slot]
		if c.class == cellNull {
			observed[slot] |= sawColumn
			continue
		}
		typ := types[slot]
		if c.class != cellText {
			observed[slot] |= sawColumn | classBits[c.class]
			if !c.convert(typ) {
				return false
			}
			continue
		}
		observed[slot] |= sawColumn
		switch typ {
		case table.ColI64:
			v, ok := formats.ParseInt64(c.raw)
			if !ok {
				return false
			}
			c.i64 = v
		case table.ColF64:
			v, ok := formats.ParseFloat64(c.raw)
			if !ok {
				return false
			}
			c.f64 = v
			if v == 0 && c.raw[0] == '-' {
				observed[slot] |= sawNegativeZero
			}
		case table.ColBool:
			c.b = formats.EqualFoldBool(c.raw, true)
			if !c.b && !formats.EqualFoldBool(c.raw, false) {
				return false
			}
		}
	}
	return true
}

func (t *fusedPartial) convertRow(row *fusedRow, types []table.ColType) bool {
	for _, slot := range row.filled {
		if slot >= len(types) {
			return false
		}
		c := &row.cells[slot]
		seen := t.schema.observed[slot]
		t.schema.observed[slot] = seen | sawColumn | classBits[c.class]
		if c.class == cellNull {
			continue
		}
		if seen&sawValue == 0 || !c.convert(types[slot]) {
			return false
		}
		if c.class == cellText && types[slot] == table.ColF64 && c.f64 == 0 && c.raw[0] == '-' {
			t.schema.observed[slot] |= sawNegativeZero
		}
	}
	return true
}

func (t *fusedPartial) observeRow(row *fusedRow) {
	for _, slot := range row.filled {
		for slot >= len(t.schema.observed) {
			t.schema.observed = append(t.schema.observed, 0)
		}
		c := &row.cells[slot]
		seen := t.schema.observed[slot] | sawColumn | classBits[c.class]
		if c.class == cellText && seen&sawStr == 0 {
			seen |= classifyText(c.raw)
		}
		t.schema.observed[slot] = seen
	}
}
