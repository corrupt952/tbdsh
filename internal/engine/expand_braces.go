package engine

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

const (
	maxBraceExpand = 10000
	maxBraceBytes  = 1 << 20
)

type braceBudget struct {
	items int
	bytes int
}

func (b *braceBudget) spend(s string) bool {
	b.items++
	b.bytes += len(s)
	return !b.exceeded()
}

func (b *braceBudget) exceeded() bool {
	return b.items > maxBraceExpand || b.bytes > maxBraceBytes
}

func expandBraces(s string) []string {
	budget := &braceBudget{}
	out := expandBracesWithin(s, budget)
	if budget.exceeded() {
		return []string{s}
	}
	return out
}

func expandBracesWithin(s string, budget *braceBudget) []string {
	if budget.exceeded() {
		return nil
	}
	group := findBraceGroup(s)
	alternatives, ok := group.alternatives(s)
	if !ok {
		if !budget.spend(s) {
			return nil
		}
		return []string{s}
	}
	var out []string
	for _, alternative := range alternatives {
		out = append(out, expandBracesWithin(s[:group.open]+alternative+s[group.close+1:], budget)...)
	}
	return out
}

type braceGroup struct {
	open   int
	close  int
	commas []int
}

func (g braceGroup) alternatives(s string) ([]string, bool) {
	if g.close == 0 {
		return nil, false
	}
	if len(g.commas) == 0 {
		return expandBraceRange(s[g.open+1 : g.close])
	}
	var out []string
	start := g.open + 1
	for _, comma := range g.commas {
		out = append(out, s[start:comma])
		start = comma + 1
	}
	return append(out, s[start:g.close]), true
}

func findBraceGroup(s string) braceGroup {
	var group braceGroup
	depth := 0
	isRange := false
	for i := 0; i < len(s); i++ {
		if end := syntax.SkipQuotedOrExpansion(s, i); end > i {
			i = end - 1
			continue
		}
		switch s[i] {
		case '{':
			if depth == 0 {
				group = braceGroup{open: i}
				isRange = false
			}
			depth++
		case ',':
			if depth == 1 {
				group.commas = append(group.commas, i)
			}
		case '.':
			if depth == 1 && strings.HasPrefix(s[i:], "..") {
				isRange = true
				i++
			}
		case '}':
			if depth > 0 {
				depth--
			}
			if depth == 0 && (len(group.commas) > 0 || isRange) {
				group.close = i
				return group
			}
		}
	}
	return braceGroup{}
}

func expandBraceRange(inner string) ([]string, bool) {
	bounds := strings.Split(inner, "..")
	if len(bounds) != 2 && len(bounds) != 3 {
		return nil, false
	}
	step := uint64(1)
	if len(bounds) == 3 {
		n, err := strconv.ParseInt(bounds[2], 10, 64)
		if err != nil || n == 0 || n == math.MinInt64 {
			return nil, false
		}
		if n < 0 {
			n = -n
		}
		step = uint64(n)
	}
	first, firstErr := strconv.ParseInt(bounds[0], 10, 64)
	last, lastErr := strconv.ParseInt(bounds[1], 10, 64)
	if firstErr == nil && lastErr == nil {
		width := zeroPaddedWidth(bounds[0], bounds[1])
		return braceSequence(first, last, step, func(n int64) string { return fmt.Sprintf("%0*d", width, n) })
	}
	if !isLetterRange(bounds[0], bounds[1]) {
		return nil, false
	}
	return braceSequence(int64(bounds[0][0]), int64(bounds[1][0]), step, func(n int64) string { return string(rune(n)) })
}

func braceSequence(first, last int64, step uint64, format func(int64) string) ([]string, bool) {
	descending := first > last
	span := uint64(last) - uint64(first)
	if descending {
		span = uint64(first) - uint64(last)
	}
	if span/step >= maxBraceExpand {
		return nil, false
	}
	out := make([]string, 0, span/step+1)
	for k := uint64(0); k <= span/step; k++ {
		offset := k * step
		if descending {
			offset = -offset
		}
		out = append(out, format(int64(uint64(first)+offset)))
	}
	return out, true
}

func zeroPaddedWidth(first, last string) int {
	a, b := strings.TrimPrefix(first, "-"), strings.TrimPrefix(last, "-")
	if (len(a) < 2 || a[0] != '0') && (len(b) < 2 || b[0] != '0') {
		return 0
	}
	if len(a) > len(b) {
		return len(a)
	}
	return len(b)
}

func isLetterRange(first, last string) bool {
	if len(first) != 1 || len(last) != 1 {
		return false
	}
	lower := func(b byte) bool { return b >= 'a' && b <= 'z' }
	upper := func(b byte) bool { return b >= 'A' && b <= 'Z' }
	return (lower(first[0]) && lower(last[0])) || (upper(first[0]) && upper(last[0]))
}
