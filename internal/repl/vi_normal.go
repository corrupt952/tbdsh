package repl

type viMode int

const (
	viInsert viMode = iota
	viNormal
)

type viState struct {
	mode    viMode
	pending rune
	find    rune
}

type viSpan struct {
	start, end int
	wholeLine  bool
}

func (e *Editor) SetViMode(enabled bool) {
	e.config.ViMode = enabled
}

func (s *lineSession) viIndicator() string {
	switch {
	case !s.editor.config.ViMode:
		return ""
	case s.vi.mode == viNormal:
		return ansiYellow + "[N] " + ansiReset
	}
	return ansiGreen + "[I] " + ansiReset
}

func (s *lineSession) enterViInsert(cursor int) bool {
	s.vi.mode = viInsert
	s.line.cursor = cursor
	return true
}

func (s *lineSession) moveInViNormal(cursor int) bool {
	s.line.cursor = cursor
	s.clampViCursor()
	return true
}

func (s *lineSession) clampViCursor() {
	if s.vi.mode != viNormal {
		return
	}
	if s.line.cursor >= len(s.line.runes) {
		s.line.cursor = len(s.line.runes) - 1
	}
	if s.line.cursor < 0 {
		s.line.cursor = 0
	}
}

func (s *lineSession) handleViNormalKey(ev keyEvent) bool {
	switch {
	case ev.kind == keyCtrlC:
		return s.interrupt()
	case ev.kind == keyCtrlD && len(s.line.runes) == 0:
		return s.endInput()
	case ev.kind == keyCtrlL:
		return s.clearTerminal()
	case s.vi.pending != 0 || s.vi.find != 0:
		return s.completeViCommand(ev)
	case ev.kind == keyRune:
		return s.handleViRune(ev.r)
	}
	switch ev.kind {
	case keyEnter:
		if s.editor.config.NeedsContinuation(s.line.text()) {
			s.enterViInsert(len(s.line.runes))
			return s.insertNewline()
		}
		return s.submit()
	case keyLeft:
		return s.moveInViNormal(s.line.cursor - 1)
	case keyRight:
		return s.moveInViNormal(s.line.cursor + 1)
	case keyHome:
		return s.moveInViNormal(0)
	case keyEnd:
		return s.moveInViNormal(len(s.line.runes))
	case keyUp:
		return s.recallPrevious()
	case keyDown:
		return s.recallNext()
	case keyCtrlR:
		return s.restoreLine(s.undo.redo(s.line))
	case keyCtrlUnderscore:
		return s.restoreLine(s.undo.pop())
	}
	return false
}

func (s *lineSession) handleViRune(r rune) bool {
	if destination, ok := viDestination(s.line, r); ok {
		return s.moveInViNormal(destination)
	}
	cursor, end := s.line.cursor, len(s.line.runes)
	switch r {
	case 'd', 'c', 'y', 'r':
		s.vi.pending = r
	case 'f', 'F', 't', 'T':
		s.vi.find = r
	case 'j':
		return s.recallNext()
	case 'k':
		return s.recallPrevious()
	case '/':
		return s.startSearch()
	case 'i':
		return s.enterViInsert(cursor)
	case 'a':
		if cursor < end {
			cursor++
		}
		return s.enterViInsert(cursor)
	case 'I':
		return s.enterViInsert(viFirstNonSpace(s.line.runes))
	case 'A':
		return s.enterViInsert(end)
	case 'x':
		return s.applyViOperator('d', viSpan{start: cursor, end: cursor + 1})
	case 'X':
		return s.applyViOperator('d', viSpan{start: cursor - 1, end: cursor})
	case 'D':
		return s.applyViOperator('d', viSpan{start: cursor, end: end})
	case 'C':
		return s.applyViOperator('c', viSpan{start: cursor, end: end})
	case 'p':
		if cursor < end {
			cursor++
		}
		return s.pasteKill(cursor)
	case 'P':
		return s.pasteKill(cursor)
	case 'u':
		return s.restoreLine(s.undo.undo(s.line))
	}
	return false
}

func (s *lineSession) completeViCommand(ev keyEvent) bool {
	command, find := s.vi.pending, s.vi.find
	if isOperator := command != 0 && command != 'r'; isOperator && find == 0 && isViFindMotion(ev) {
		s.vi.find = ev.r
		return false
	}
	s.vi.pending, s.vi.find = 0, 0
	switch {
	case ev.kind != keyRune:
		return false
	case command == 'r':
		return s.replaceRune(ev.r)
	case command == 0:
		destination, found := viFindRune(s.line.runes, s.line.cursor, find, ev.r)
		return found && s.moveInViNormal(destination)
	}
	span, ok := s.viOperatorSpan(command, find, ev.r)
	return ok && s.applyViOperator(command, span)
}

func isViFindMotion(ev keyEvent) bool {
	if ev.kind != keyRune {
		return false
	}
	switch ev.r {
	case 'f', 'F', 't', 'T':
		return true
	}
	return false
}

func (s *lineSession) viOperatorSpan(operator, find, target rune) (viSpan, bool) {
	runes, cursor := s.line.runes, s.line.cursor
	switch {
	case find != 0:
		destination, found := viFindRune(runes, cursor, find, target)
		if destination < cursor {
			return viSpan{start: destination, end: cursor + 1}, found
		}
		return viSpan{start: cursor, end: destination + 1}, found
	case target == operator:
		return viSpan{start: 0, end: len(runes), wholeLine: true}, true
	case target == '$':
		return viSpan{start: cursor, end: len(runes)}, true
	case target == 'w' && operator == 'c':
		return viSpan{start: cursor, end: viChangeWordEnd(runes, cursor)}, true
	case target == 'w':
		return viSpan{start: cursor, end: viNextWordStart(runes, cursor)}, true
	}
	return viSpan{}, false
}

func (s *lineSession) applyViOperator(operator rune, span viSpan) bool {
	if span.start < 0 || span.end > len(s.line.runes) {
		return false
	}
	empty := span.start == span.end
	switch operator {
	case 'y':
		s.editor.kills.push(string(s.line.runes[span.start:span.end]))
		if !span.wholeLine {
			s.line.cursor = span.start
		}
		return true
	case 'd':
		if empty {
			return false
		}
	case 'c':
		s.vi.mode = viInsert
	}
	s.undo.push(s.line)
	s.editor.kills.push(s.line.cut(span.start, span.end))
	s.clampViCursor()
	return true
}

func (s *lineSession) replaceRune(r rune) bool {
	if s.line.atEnd() {
		return false
	}
	s.undo.push(s.line)
	cursor := s.line.cursor
	s.line.replace(cursor, cursor+1, []rune{r})
	s.line.cursor = cursor
	return true
}

func (s *lineSession) pasteKill(at int) bool {
	text := s.editor.kills.latest()
	if text == "" {
		return false
	}
	s.undo.push(s.line)
	s.line.replace(at, at, []rune(text))
	s.line.cursor--
	return true
}
