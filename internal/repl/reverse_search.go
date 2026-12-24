package repl

import (
	"fmt"
	"strings"
	"time"
)

var searchDurationSteps = []struct {
	minMs int64
	label string
}{
	{0, ""},
	{100, "100ms"},
	{1000, "1s"},
}

type reverseSearch struct {
	active       bool
	query        []rune
	onlyOK       bool
	onlyDir      bool
	durationStep int
	matches      []HistoryEntry
	selected     int
}

func (r *reverseSearch) match() (HistoryEntry, bool) {
	if len(r.matches) == 0 {
		return HistoryEntry{}, false
	}
	return r.matches[r.selected], true
}

func (r *reverseSearch) move(delta int) {
	if n := len(r.matches); n > 0 {
		r.selected = (r.selected + delta + n) % n
	}
}

func (s *lineSession) startSearch() bool {
	s.search = reverseSearch{active: true}
	s.updateMatches()
	return true
}

func (s *lineSession) updateMatches() {
	_ = s.editor.history.sync()
	s.search.selected = 0
	s.search.matches = s.editor.history.search(historyQuery{
		text:          string(s.search.query),
		dir:           s.editor.config.CurrentDirFunc(),
		onlyOK:        s.search.onlyOK,
		onlyDir:       s.search.onlyDir,
		minDurationMs: searchDurationSteps[s.search.durationStep].minMs,
	})
}

func (s *lineSession) handleSearchKey(ev keyEvent) bool {
	switch ev.kind {
	case keyNone:
		return false
	case keyRune:
		s.search.query = append(s.search.query, ev.r)
		s.updateMatches()
	case keyBackspace:
		if n := len(s.search.query); n > 0 {
			s.search.query = s.search.query[:n-1]
			s.updateMatches()
		}
	case keyCtrlR, keyUp:
		s.search.move(1)
	case keyDown:
		s.search.move(-1)
	case keyCtrlD, keyAltD:
		s.search.onlyDir = !s.search.onlyDir
		s.updateMatches()
	case keyCtrlO, keyAltO:
		s.search.onlyOK = !s.search.onlyOK
		s.updateMatches()
	case keyCtrlT, keyAltT:
		s.search.durationStep = (s.search.durationStep + 1) % len(searchDurationSteps)
		s.updateMatches()
	case keyEnter:
		if s.acceptMatch() {
			return s.submit()
		}
	case keyAltEnter:
		return s.escapeSearchThenSubmit()
	case keyEsc, keyCtrlG:
		s.search.active = false
	case keyCtrlC:
		s.search.active = false
		s.line = lineBuffer{}
		s.undo = undoStack{}
	case keyTab, keyRight:
		before := s.line
		if s.acceptMatch() {
			s.undo.push(before)
		}
	default:
		s.acceptMatch()
	}
	return true
}

func (s *lineSession) escapeSearchThenSubmit() bool {
	s.search.active = false
	return s.submit()
}

func (s *lineSession) acceptMatch() bool {
	s.search.active = false
	entry, ok := s.search.match()
	if ok {
		s.setLine(entry.Command)
	}
	return ok
}

func (r *reverseSearch) row(cwd string, width int) string {
	var b strings.Builder
	b.WriteString("(reverse-i-search")
	if r.onlyOK {
		b.WriteString(" " + ansiGreen + "[ok]" + ansiReset)
	}
	if r.onlyDir {
		b.WriteString(" " + ansiCyan + "[dir]" + ansiReset)
	}
	if label := searchDurationSteps[r.durationStep].label; label != "" {
		b.WriteString(" " + ansiYellow + "[>=" + label + "]" + ansiReset)
	}
	b.WriteString(")`" + showControlsInline(string(r.query)) + "`: ")
	if entry, ok := r.match(); ok {
		b.WriteString(strings.Join(r.badges(entry, cwd), " ") + " ")
		b.WriteString(showControlsInline(strings.ReplaceAll(entry.Command, "\n", " ↵ ")))
	}
	if row := b.String(); stringWidth(row) < width {
		return row
	}
	return truncateWidth(StripANSI(b.String()), width-1)
}

func (r *reverseSearch) badges(entry HistoryEntry, cwd string) []string {
	badges := []string{ansiGreen + "✓" + ansiReset}
	if entry.ExitCode != 0 {
		badges[0] = fmt.Sprintf("%s✗%d%s", ansiRed, entry.ExitCode, ansiReset)
	}
	if entry.DurationMs > 0 {
		elapsed := time.Duration(entry.DurationMs) * time.Millisecond
		badges = append(badges, ansiDim+formatDuration(elapsed)+ansiReset)
	}
	if entry.HasRows || entry.Rows > 0 {
		badges = append(badges, fmt.Sprintf("%s%dr%s", ansiDim, entry.Rows, ansiReset))
	}
	if cwd != "" && cleanDir(entry.Dir) == cleanDir(cwd) {
		badges = append(badges, ansiCyan+"[here]"+ansiReset)
	}
	if len(r.matches) > 1 {
		badges = append(badges, fmt.Sprintf("%s(%d/%d)%s", ansiDim, r.selected+1, len(r.matches), ansiReset))
	}
	return badges
}
