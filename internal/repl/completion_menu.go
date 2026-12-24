package repl

import (
	"strings"
	"unicode"
)

const (
	maxMenuRows   = 8
	menuIndent    = "  "
	menuHintSpace = 2
)

type Candidate struct {
	Value   string
	Display string
	Hint    string
}

func (c Candidate) label() string {
	if c.Display != "" {
		return showControlsInline(c.Display)
	}
	return showControlsInline(c.Value)
}

type completionMenu struct {
	candidates []Candidate
	selected   int
	original   lineBuffer
}

func (m *completionMenu) isOpen() bool {
	return len(m.candidates) > 0
}

func (m *completionMenu) close() {
	*m = completionMenu{}
}

func (m *completionMenu) move(delta int) {
	m.selected = (m.selected + delta + len(m.candidates)) % len(m.candidates)
}

func (m *completionMenu) completedLine() lineBuffer {
	return m.original.withCompletion(m.candidates[m.selected].Value)
}

func (b lineBuffer) withCompletion(value string) lineBuffer {
	start := b.cursor
	for start > 0 && !unicode.IsSpace(b.runes[start-1]) && b.runes[start-1] != '|' && b.runes[start-1] != ';' {
		start--
	}
	b.replace(start, b.cursor, []rune(value))
	return b
}

func (m *completionMenu) rows(width int) []string {
	start := 0
	if m.selected >= maxMenuRows {
		start = m.selected - maxMenuRows + 1
	}
	end := start + maxMenuRows
	if end > len(m.candidates) {
		end = len(m.candidates)
	}
	shown := m.candidates[start:end]

	labelWidth := 0
	for _, c := range shown {
		if w := stringWidth(c.label()); w > labelWidth {
			labelWidth = w
		}
	}
	if half := width / 2; half > 0 && labelWidth > half {
		labelWidth = half
	}

	rows := make([]string, len(shown))
	for i, c := range shown {
		rows[i] = c.menuRow(labelWidth, width-1, start+i == m.selected)
	}
	return rows
}

func (c Candidate) menuRow(labelWidth, limit int, selected bool) string {
	label := menuIndent + c.label()
	c.Hint = showControlsInline(c.Hint)
	if c.Hint != "" {
		padding := menuHintSpace
		if w := stringWidth(c.label()); w < labelWidth {
			padding += labelWidth - w
		}
		label += strings.Repeat(" ", padding)
	}
	if selected {
		return ansiReverse + truncateWidth(label+c.Hint, limit) + ansiReset
	}
	hint := truncateWidth(c.Hint, limit-stringWidth(label))
	if hint == "" {
		return truncateWidth(label, limit)
	}
	return label + ansiDim + hint + ansiReset
}

func (s *lineSession) complete(delta int) bool {
	if s.menu.isOpen() {
		s.menu.move(delta)
		s.line = s.menu.completedLine()
		return true
	}
	candidates := s.editor.config.Complete(s.line.text(), s.line.cursorByte())
	switch len(candidates) {
	case 0:
		return false
	case 1:
		s.undo.push(s.line)
		s.line = s.line.withCompletion(candidates[0].Value)
		return true
	}
	s.undo.push(s.line)
	s.menu = completionMenu{candidates: candidates, original: s.line}
	if delta < 0 {
		s.menu.selected = len(candidates) - 1
	}
	s.line = s.menu.completedLine()
	return true
}
