package repl

import (
	"sort"
	"strings"
)

type historyQuery struct {
	text          string
	dir           string
	onlyOK        bool
	onlyDir       bool
	minDurationMs int64
}

type matchTier int

const (
	matchAny matchTier = iota
	matchFuzzy
	matchSubstring
	matchPrefix
)

type historyMatch struct {
	entry    HistoryEntry
	tier     matchTier
	affinity int
	quality  int
}

func (m historyMatch) better(other historyMatch) bool {
	if m.tier != other.tier {
		return m.tier > other.tier
	}
	if m.affinity != other.affinity {
		return m.affinity > other.affinity
	}
	return m.quality > other.quality
}

func (h *history) search(q historyQuery) []HistoryEntry {
	q.text = strings.ToLower(q.text)
	q.dir = cleanDir(q.dir)

	seen := make(map[string]bool)
	var matches []historyMatch
	for i := len(h.entries) - 1; i >= 0; i-- {
		entry := h.entries[i]
		if seen[entry.Command] {
			continue
		}
		if match, ok := q.match(entry); ok {
			seen[entry.Command] = true
			matches = append(matches, match)
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].better(matches[j])
	})

	out := make([]HistoryEntry, len(matches))
	for i, match := range matches {
		out[i] = match.entry
	}
	return out
}

func (q historyQuery) match(entry HistoryEntry) (historyMatch, bool) {
	sameDir := q.dir != "" && cleanDir(entry.Dir) == q.dir
	switch {
	case q.onlyOK && entry.ExitCode != 0,
		entry.DurationMs < q.minDurationMs,
		q.onlyDir && q.dir != "" && !sameDir:
		return historyMatch{}, false
	}
	tier, quality, ok := matchCommand(q.text, entry.Command)
	if !ok {
		return historyMatch{}, false
	}
	match := historyMatch{entry: entry, tier: tier, quality: quality}
	if sameDir {
		match.affinity += 250
	}
	if q.text != "" && entry.ExitCode == 0 {
		match.affinity += 50
	}
	return match, true
}

func matchCommand(query, command string) (tier matchTier, quality int, ok bool) {
	if query == "" {
		return matchAny, 0, true
	}
	lower := strings.ToLower(command)
	switch at := strings.Index(lower, query); {
	case at == 0:
		return matchPrefix, 1000 - len(command), true
	case at > 0:
		return matchSubstring, 500 - at*2 - (len(command) - len(query)), true
	}
	quality, ok = subsequenceQuality([]rune(query), []rune(lower))
	return matchFuzzy, quality, ok
}

func subsequenceQuality(pattern, candidate []rune) (int, bool) {
	quality := 0
	matched := 0
	previous := -2
	for i := 0; i < len(candidate) && matched < len(pattern); i++ {
		if candidate[i] != pattern[matched] {
			continue
		}
		quality += 10
		if i == previous+1 {
			quality += 15
		}
		if i == 0 || isWordSeparator(candidate[i-1]) {
			quality += 12
		}
		if i == matched {
			quality += 5
		}
		previous = i
		matched++
	}
	if matched != len(pattern) {
		return 0, false
	}
	return quality - (len(candidate) - len(pattern)), true
}
