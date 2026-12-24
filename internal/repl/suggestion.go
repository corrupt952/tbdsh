package repl

import "strings"

const suggestionFrequencyWeight = 10

func (h *history) suggest(prefix, dir string) string {
	if prefix == "" {
		return ""
	}
	if command := h.latestInDir(prefix, cleanDir(dir)); command != "" {
		return command
	}
	return h.mostUsed(prefix)
}

func (h *history) latestInDir(prefix, dir string) string {
	if dir == "" {
		return ""
	}
	for i := len(h.entries) - 1; i >= 0; i-- {
		entry := h.entries[i]
		if cleanDir(entry.Dir) == dir && extends(entry.Command, prefix) {
			return entry.Command
		}
	}
	return ""
}

func (h *history) mostUsed(prefix string) string {
	uses := make(map[string]int)
	for _, entry := range h.entries {
		if extends(entry.Command, prefix) {
			uses[entry.Command]++
		}
	}
	best, bestScore := "", -1
	for i := len(h.entries) - 1; i >= 0; i-- {
		command := h.entries[i].Command
		if uses[command] == 0 {
			continue
		}
		if score := i + uses[command]*suggestionFrequencyWeight; score > bestScore {
			best, bestScore = command, score
		}
		delete(uses, command)
	}
	return best
}

func extends(command, prefix string) bool {
	return len(command) > len(prefix) && strings.HasPrefix(command, prefix)
}
