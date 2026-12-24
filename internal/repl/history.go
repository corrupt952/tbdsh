package repl

import (
	"path/filepath"
	"strings"
	"time"
)

type HistoryEntry struct {
	Command    string    `json:"cmd"`
	Dir        string    `json:"dir,omitempty"`
	Timestamp  time.Time `json:"ts,omitempty"`
	ExitCode   int       `json:"exit,omitempty"`
	DurationMs int64     `json:"dur_ms,omitempty"`
	Rows       int       `json:"rows,omitempty"`
	HasRows    bool      `json:"has_rows,omitempty"`
}

type history struct {
	entries  []HistoryEntry
	limit    int
	path     string
	fileSize int64
	fileTime time.Time
}

func (e *Editor) History() []HistoryEntry {
	return append([]HistoryEntry{}, e.history.entries...)
}

func (e *Editor) AddHistoryRecord(rec HistoryEntry) {
	if rec.Dir == "" {
		rec.Dir = e.config.CurrentDirFunc()
	}
	e.history.add(rec)
}

func (h *history) add(rec HistoryEntry) {
	rec.Command = strings.TrimSpace(rec.Command)
	if rec.Command == "" {
		return
	}
	rec.Dir = cleanDir(rec.Dir)
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now()
	}
	var previous HistoryEntry
	if n := len(h.entries); n > 0 {
		previous = h.entries[n-1]
	}
	h.entries = appendEntry(h.entries, rec)
	h.trim()
	stored := h.entries[len(h.entries)-1]
	if stored.Command == previous.Command && stored.Dir == previous.Dir && stored.ExitCode == previous.ExitCode {
		return
	}
	_ = h.appendToFile(stored)
}

func appendEntry(entries []HistoryEntry, rec HistoryEntry) []HistoryEntry {
	n := len(entries)
	if n == 0 || entries[n-1].Command != rec.Command {
		return append(entries, rec)
	}
	if rec.Dir == "" {
		rec.Dir = entries[n-1].Dir
	}
	entries[n-1] = rec
	return entries
}

func (h *history) trim() {
	if len(h.entries) > h.limit {
		h.entries = h.entries[len(h.entries)-h.limit:]
	}
}

func cleanDir(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}
