package repl

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const historyRecordPrefix = `{"cmd":`

func DefaultHistoryPath() string {
	for _, name := range []string{"TBDSH_HISTFILE", "HISTFILE"} {
		if path := os.Getenv(name); path != "" {
			return path
		}
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "tbdsh", "history")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "tbdsh", "history")
}

func (h *history) sync() error {
	if h.path == "" {
		return nil
	}
	info, err := os.Stat(h.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() == h.fileSize && info.ModTime().Equal(h.fileTime) {
		return nil
	}
	if unlock, err := h.lock(); err == nil {
		defer unlock()
	}
	return h.readFile()
}

func (h *history) lock() (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return nil, err
	}
	return lockHistoryFile(h.path)
}

func (h *history) readFile() error {
	f, err := os.Open(h.path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return nil
	}

	entries, err := parseHistory(f)
	if err != nil {
		return err
	}
	h.entries = entries
	h.trim()
	h.fileSize = info.Size()
	h.fileTime = info.ModTime()
	return nil
}

func parseHistory(r io.Reader) ([]HistoryEntry, error) {
	var entries []HistoryEntry
	reader := bufio.NewReader(r)
	for {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if entry, ok := parseHistoryLine(line); ok {
			entries = appendEntry(entries, entry)
		}
		if err != nil {
			return entries, nil
		}
	}
}

func (h *history) appendToFile(entry HistoryEntry) error {
	if h.path == "" {
		return nil
	}
	unlock, err := h.lock()
	if err != nil {
		return err
	}
	defer unlock()
	f, err := os.OpenFile(h.path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	line := formatHistoryLine(entry)
	if endsMidLine(f) {
		line = "\n" + line
	}
	if _, err := f.WriteString(line); err != nil {
		_ = f.Close()
		return err
	}
	info, statErr := f.Stat()
	if err := f.Close(); err != nil {
		return err
	}
	fileMatchesMemory := statErr == nil && info.Size() == h.fileSize+int64(len(line))
	if fileMatchesMemory {
		h.fileSize = info.Size()
		h.fileTime = info.ModTime()
	}
	return nil
}

func endsMidLine(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return false
	}
	last := make([]byte, 1)
	_, err = f.ReadAt(last, info.Size()-1)
	return err == nil && last[0] != '\n'
}

func formatHistoryLine(entry HistoryEntry) string {
	hasResult := entry.ExitCode != 0 || entry.DurationMs > 0 || entry.HasRows || entry.Rows != 0
	if hasResult || strings.Contains(entry.Command, "\n") {
		if data, err := json.Marshal(entry); err == nil {
			return string(data) + "\n"
		}
	}
	fields := []string{strconv.FormatInt(entry.Timestamp.Unix(), 10)}
	if entry.Dir != "" {
		fields = append(fields, escapeHistoryField(entry.Dir))
	}
	return strings.Join(append(fields, escapeHistoryField(entry.Command)), "\t") + "\n"
}

func parseHistoryLine(line string) (HistoryEntry, bool) {
	if entry, ok := parseHistoryJSON(line); ok {
		return entry, true
	}
	if strings.HasPrefix(line, historyRecordPrefix) {
		return HistoryEntry{}, false
	}
	entry := HistoryEntry{Command: line}
	fields := strings.SplitN(line, "\t", 3)
	if seconds, err := strconv.ParseInt(fields[0], 10, 64); err == nil && len(fields) > 1 {
		entry.Timestamp = time.Unix(seconds, 0)
		entry.Command = unescapeHistoryField(fields[len(fields)-1])
		if len(fields) == 3 {
			entry.Dir = cleanDir(unescapeHistoryField(fields[1]))
		}
	}
	return entry, entry.Command != ""
}

func parseHistoryJSON(line string) (HistoryEntry, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") {
		return HistoryEntry{}, false
	}
	var entry HistoryEntry
	if err := json.Unmarshal([]byte(trimmed), &entry); err != nil {
		return HistoryEntry{}, false
	}
	entry.Command = strings.TrimSpace(entry.Command)
	entry.Dir = cleanDir(entry.Dir)
	return entry, entry.Command != ""
}

var historyFieldEscaper = strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r")

func escapeHistoryField(s string) string {
	return historyFieldEscaper.Replace(s)
}

func unescapeHistoryField(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
