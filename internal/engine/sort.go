package engine

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

type sortKey struct {
	col  *table.Column
	desc bool
}

type numericSortItem struct {
	key uint64
	idx int32
}

func (k sortKey) compare(a, b int) int {
	nullA, nullB := k.col.IsNull(a), k.col.IsNull(b)
	switch {
	case nullA && nullB:
		return 0
	case nullA:
		return 1
	case nullB:
		return -1
	}
	cmp := compareColCells(k.col, a, b)
	if k.desc {
		return -cmp
	}
	return cmp
}

func compareKeysStable(keys []sortKey, a, b int) bool {
	for _, k := range keys {
		if cmp := k.compare(a, b); cmp != 0 {
			return cmp < 0
		}
	}
	return a < b
}

func int64SortKey(v int64, desc bool) uint64 {
	k := uint64(v) ^ (1 << 63)
	if desc {
		return ^k
	}
	return k
}

func float64SortKey(v float64, desc bool) uint64 {
	var k uint64
	if !math.IsNaN(v) {
		if v == 0 {
			v = 0
		}
		bits := math.Float64bits(v)
		if bits&(1<<63) != 0 {
			k = ^bits
		} else {
			k = bits ^ (1 << 63)
		}
	}
	if desc {
		return ^k
	}
	return k
}

func opSort(tbl *table.Table, args []string) (*table.Table, error) {
	return opSortLimit(tbl, args, -1)
}

func opSortLimit(tbl *table.Table, args []string, limit int) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("sort: no input table")
	}
	if len(args) == 0 {
		if limit >= 0 {
			return tbl.Slice(0, limit), nil
		}
		return tbl, nil
	}
	keys, err := parseSortKeys(tbl, args)
	if err != nil {
		return nil, err
	}
	n := tbl.RowCount()
	if limit == 0 || n == 0 {
		return tbl.CloneSchema(), nil
	}
	if limit > 0 && limit < n {
		if limit < n/4 {
			return tbl.Materialize(selectTopKIndices(keys, n, limit)), nil
		}
		indices := sortAllIndices(keys, n)
		return tbl.Materialize(indices[:limit]), nil
	}
	return tbl.Materialize(sortAllIndices(keys, n)), nil
}

func sortAllIndices(keys []sortKey, n int) []int {
	if len(keys) == 1 {
		k := keys[0]
		switch k.col.Type {
		case table.ColI64, table.ColF64:
			return sortSingleNumeric(k, n)
		case table.ColBool:
			return sortSingleBool(k, n)
		case table.ColStr:
			return sortSingleStr(k, n)
		}
	}
	indices := make([]int, n)
	for r := range indices {
		indices[r] = r
	}
	sort.Slice(indices, func(a, b int) bool {
		return compareKeysStable(keys, indices[a], indices[b])
	})
	return indices
}

func sortSingleBool(k sortKey, n int) []int {
	hasNulls := k.col.HasNulls()
	bools := k.col.Bool
	firstVal := k.desc
	firstCount, secondCount, nullCount := 0, 0, 0
	for r := 0; r < n; r++ {
		if hasNulls && k.col.IsNull(r) {
			nullCount++
		} else if bools[r] == firstVal {
			firstCount++
		} else {
			secondCount++
		}
	}
	indices := make([]int, n)
	p0, p1, p2 := 0, firstCount, firstCount+secondCount
	for r := 0; r < n; r++ {
		if hasNulls && k.col.IsNull(r) {
			indices[p2] = r
			p2++
		} else if bools[r] == firstVal {
			indices[p0] = r
			p0++
		} else {
			indices[p1] = r
			p1++
		}
	}
	return indices
}

func sortSingleStr(k sortKey, n int) []int {
	c := k.col
	hasNulls := c.HasNulls()
	var indices []int
	var nulls []int
	if !hasNulls {
		indices = make([]int, n)
		for r := range indices {
			indices[r] = r
		}
	} else {
		indices = make([]int, 0, n)
		for r := 0; r < n; r++ {
			if c.IsNull(r) {
				nulls = append(nulls, r)
			} else {
				indices = append(indices, r)
			}
		}
	}
	data := c.StrData
	off := c.StrOff
	if k.desc {
		sort.Slice(indices, func(a, b int) bool {
			ia, ib := indices[a], indices[b]
			cmp := bytes.Compare(data[off[ia]:off[ia+1]], data[off[ib]:off[ib+1]])
			if cmp != 0 {
				return cmp > 0
			}
			return ia < ib
		})
	} else {
		sort.Slice(indices, func(a, b int) bool {
			ia, ib := indices[a], indices[b]
			cmp := bytes.Compare(data[off[ia]:off[ia+1]], data[off[ib]:off[ib+1]])
			if cmp != 0 {
				return cmp < 0
			}
			return ia < ib
		})
	}
	if len(nulls) > 0 {
		indices = append(indices, nulls...)
	}
	return indices
}

func sortSingleNumeric(k sortKey, n int) []int {
	c := k.col
	hasNulls := c.HasNulls()
	items := make([]numericSortItem, 0, n)
	var nulls []int
	if c.Type == table.ColI64 {
		vals := c.I64
		if !hasNulls {
			items = items[:n]
			for r := 0; r < n; r++ {
				items[r] = numericSortItem{key: int64SortKey(vals[r], k.desc), idx: int32(r)}
			}
		} else {
			for r := 0; r < n; r++ {
				if c.IsNull(r) {
					nulls = append(nulls, r)
				} else {
					items = append(items, numericSortItem{key: int64SortKey(vals[r], k.desc), idx: int32(r)})
				}
			}
		}
	} else {
		vals := c.F64
		if !hasNulls {
			items = items[:n]
			for r := 0; r < n; r++ {
				items[r] = numericSortItem{key: float64SortKey(vals[r], k.desc), idx: int32(r)}
			}
		} else {
			for r := 0; r < n; r++ {
				if c.IsNull(r) {
					nulls = append(nulls, r)
				} else {
					items = append(items, numericSortItem{key: float64SortKey(vals[r], k.desc), idx: int32(r)})
				}
			}
		}
	}
	if len(items) < 256 {
		sort.Slice(items, func(a, b int) bool {
			if items[a].key != items[b].key {
				return items[a].key < items[b].key
			}
			return items[a].idx < items[b].idx
		})
	} else {
		items = radixSortNumeric(items)
	}
	indices := make([]int, n)
	for i, it := range items {
		indices[i] = int(it.idx)
	}
	copy(indices[len(items):], nulls)
	return indices
}

func radixSortNumeric(items []numericSortItem) []numericSortItem {
	n := len(items)
	var counts [8][256]int
	for _, it := range items {
		k := it.key
		counts[0][byte(k)]++
		counts[1][byte(k>>8)]++
		counts[2][byte(k>>16)]++
		counts[3][byte(k>>24)]++
		counts[4][byte(k>>32)]++
		counts[5][byte(k>>40)]++
		counts[6][byte(k>>48)]++
		counts[7][byte(k>>56)]++
	}
	src := items
	var dst []numericSortItem
	for pass := 0; pass < 8; pass++ {
		shift := uint(pass * 8)
		c := &counts[pass]
		firstBucket := byte(src[0].key >> shift)
		if c[firstBucket] == n {
			continue
		}
		if dst == nil {
			dst = make([]numericSortItem, n)
		}
		var offsets [256]int
		total := 0
		for b := 0; b < 256; b++ {
			offsets[b] = total
			total += c[b]
		}
		for _, it := range src {
			bucket := byte(it.key >> shift)
			pos := offsets[bucket]
			dst[pos] = it
			offsets[bucket] = pos + 1
		}
		src, dst = dst, src
	}
	return src
}

func numericItemWorse(a, b numericSortItem) bool {
	if a.key != b.key {
		return a.key > b.key
	}
	return a.idx > b.idx
}

func siftDownNumeric(h []numericSortItem, i int) {
	n := len(h)
	for {
		left := 2*i + 1
		if left >= n {
			return
		}
		worst := left
		if right := left + 1; right < n && numericItemWorse(h[right], h[left]) {
			worst = right
		}
		if !numericItemWorse(h[worst], h[i]) {
			return
		}
		h[i], h[worst] = h[worst], h[i]
		i = worst
	}
}

func selectTopKIndices(keys []sortKey, n, k int) []int {
	if len(keys) == 1 && (keys[0].col.Type == table.ColI64 || keys[0].col.Type == table.ColF64) {
		return selectTopKNumeric(keys[0], n, k)
	}
	return selectTopKGeneric(keys, n, k)
}

func selectTopKNumeric(sk sortKey, n, k int) []int {
	c := sk.col
	hasNulls := c.HasNulls()
	heap := make([]numericSortItem, 0, k)
	var nulls []int
	push := func(key uint64, r int) {
		it := numericSortItem{key: key, idx: int32(r)}
		if len(heap) < k {
			heap = append(heap, it)
			if len(heap) == k {
				for i := k/2 - 1; i >= 0; i-- {
					siftDownNumeric(heap, i)
				}
			}
			return
		}
		if numericItemWorse(heap[0], it) {
			heap[0] = it
			siftDownNumeric(heap, 0)
		}
	}
	if c.Type == table.ColI64 {
		vals := c.I64
		if !hasNulls {
			for r := 0; r < n; r++ {
				push(int64SortKey(vals[r], sk.desc), r)
			}
		} else {
			for r := 0; r < n; r++ {
				if c.IsNull(r) {
					if len(nulls) < k {
						nulls = append(nulls, r)
					}
				} else {
					push(int64SortKey(vals[r], sk.desc), r)
				}
			}
		}
	} else {
		vals := c.F64
		if !hasNulls {
			for r := 0; r < n; r++ {
				push(float64SortKey(vals[r], sk.desc), r)
			}
		} else {
			for r := 0; r < n; r++ {
				if c.IsNull(r) {
					if len(nulls) < k {
						nulls = append(nulls, r)
					}
				} else {
					push(float64SortKey(vals[r], sk.desc), r)
				}
			}
		}
	}
	sort.Slice(heap, func(a, b int) bool {
		if heap[a].key != heap[b].key {
			return heap[a].key < heap[b].key
		}
		return heap[a].idx < heap[b].idx
	})
	out := make([]int, 0, k)
	for _, it := range heap {
		out = append(out, int(it.idx))
	}
	for i := 0; len(out) < k && i < len(nulls); i++ {
		out = append(out, nulls[i])
	}
	return out
}

func selectTopKGeneric(keys []sortKey, n, k int) []int {
	heap := make([]int, k)
	for i := 0; i < k; i++ {
		heap[i] = i
	}
	siftDown := func(i int) {
		for {
			left := 2*i + 1
			if left >= k {
				return
			}
			worst := left
			if right := left + 1; right < k && compareKeysStable(keys, heap[left], heap[right]) {
				worst = right
			}
			if !compareKeysStable(keys, heap[i], heap[worst]) {
				return
			}
			heap[i], heap[worst] = heap[worst], heap[i]
			i = worst
		}
	}
	for i := k/2 - 1; i >= 0; i-- {
		siftDown(i)
	}
	for r := k; r < n; r++ {
		if compareKeysStable(keys, r, heap[0]) {
			heap[0] = r
			siftDown(0)
		}
	}
	sort.Slice(heap, func(a, b int) bool {
		return compareKeysStable(keys, heap[a], heap[b])
	})
	return heap
}

func parseSortKeys(tbl *table.Table, args []string) ([]sortKey, error) {
	var keys []sortKey
	allDesc := false
	for i := 0; i < len(args); i++ {
		name := strings.TrimRight(args[i], ",")
		switch strings.ToLower(name) {
		case "-r", "--reverse", "--desc":
			if len(keys) > 0 {
				keys[len(keys)-1].desc = true
			} else {
				allDesc = true
			}
			continue
		}
		ci := tbl.FindCol(name)
		if ci < 0 {
			return nil, fmt.Errorf("sort: unknown column %q", name)
		}
		key := sortKey{col: &tbl.Cols[ci], desc: allDesc}
		if i+1 < len(args) {
			switch strings.ToLower(strings.TrimRight(args[i+1], ",")) {
			case "desc", "descending", "--desc", "-r", "--reverse":
				key.desc = true
				i++
			case "asc", "ascending", "--asc":
				key.desc = false
				i++
			}
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func compareColCells(c *table.Column, a, b int) int {
	switch c.Type {
	case table.ColI64:
		return compareInts(c.I64[a], c.I64[b])
	case table.ColF64:
		return compareFloats(c.F64[a], c.F64[b])
	case table.ColBool:
		return compareBools(c.Bool[a], c.Bool[b])
	case table.ColStr:
		return bytes.Compare(
			c.StrData[c.StrOff[a]:c.StrOff[a+1]],
			c.StrData[c.StrOff[b]:c.StrOff[b+1]],
		)
	}
	return 0
}
