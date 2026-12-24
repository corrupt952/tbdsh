package table

import (
	"bufio"
	"runtime"
	"sync"
)

const (
	parallelFormatThreshold = 8192
	parallelFormatBatchRows = 32768
	maxFormatWorkers        = 8
)

func writeRowsParallel(w *bufio.Writer, limit int, formatRange func(start, end int) ([]byte, error)) error {
	workers := runtime.NumCPU()
	if workers > maxFormatWorkers {
		workers = maxFormatWorkers
	}
	if workers < 2 || limit < parallelFormatThreshold {
		buf, err := formatRange(0, limit)
		if err != nil {
			return err
		}
		if len(buf) > 0 {
			_, err = w.Write(buf)
		}
		return err
	}
	for batchStart := 0; batchStart < limit; batchStart += parallelFormatBatchRows {
		batchEnd := batchStart + parallelFormatBatchRows
		if batchEnd > limit {
			batchEnd = limit
		}
		batchLen := batchEnd - batchStart
		n := workers
		if batchLen < n*256 {
			n = 1
		}
		if n == 1 {
			buf, err := formatRange(batchStart, batchEnd)
			if err != nil {
				return err
			}
			if len(buf) > 0 {
				if _, err := w.Write(buf); err != nil {
					return err
				}
			}
			continue
		}
		chunks := make([][]byte, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		wg.Add(n - 1)
		for i := 1; i < n; i++ {
			s := batchStart + batchLen*i/n
			e := batchStart + batchLen*(i+1)/n
			go func(idx, start, end int) {
				defer wg.Done()
				chunks[idx], errs[idx] = formatRange(start, end)
			}(i, s, e)
		}
		chunks[0], errs[0] = formatRange(batchStart, batchStart+batchLen/n)
		wg.Wait()
		for i := 0; i < n; i++ {
			if errs[i] != nil {
				return errs[i]
			}
			if len(chunks[i]) > 0 {
				if _, err := w.Write(chunks[i]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
