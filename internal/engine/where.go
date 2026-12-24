package engine

import (
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	parallelWhereThreshold = 50000
	maxWhereWorkers        = 16
)

func (s *Session) opWhere(tbl *table.Table, exprStr string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("where: no input table")
	}
	exprStr = strings.TrimSpace(exprStr)
	if exprStr == "" {
		return nil, fmt.Errorf("where: missing filter expression")
	}
	env, expr, err := s.prepareRowExpr(tbl, exprStr)
	if err != nil {
		return nil, fmt.Errorf("where: %w", err)
	}
	compiled, err := env.compileRowExpr(expr)
	if err != nil {
		return nil, fmt.Errorf("where: %w", err)
	}

	n := tbl.RowCount()
	workers := 1
	if n >= parallelWhereThreshold {
		workers = whereWorkers()
	}
	kept := make([][]int, workers)
	errs := make([]error, workers)
	if workers == 1 {
		kept[0], errs[0] = env.truthyRows(compiled, 0, n)
	} else {
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func(w int) {
				defer wg.Done()
				kept[w], errs[w] = env.truthyRows(compiled, n*w/workers, n*(w+1)/workers)
			}(w)
		}
		wg.Wait()
	}

	total := 0
	for w := range kept {
		if errs[w] != nil {
			return nil, fmt.Errorf("where: %w", errs[w])
		}
		total += len(kept[w])
	}
	indices := make([]int, 0, total)
	for w := range kept {
		indices = append(indices, kept[w]...)
	}
	return tbl.Materialize(indices), nil
}

func whereWorkers() int {
	workers := runtime.NumCPU()
	if workers < 2 {
		return 2
	}
	if workers > maxWhereWorkers {
		return maxWhereWorkers
	}
	return workers
}

func (e *exprEnv) truthyRows(compiled *compiledExpr, start, end int) ([]int, error) {
	if rows, ok := compiled.truthyRowsFast(start, end); ok {
		return rows, nil
	}
	var rows []int
	for r := start; r < end; r++ {
		v, err := compiled.eval(e, r)
		if err != nil {
			return nil, err
		}
		if v.isTruthy() {
			rows = append(rows, r)
		}
	}
	return rows, nil
}
