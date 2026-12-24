package repl

var insertKeys = map[keyKind]func(*lineSession) bool{
	keyEnter:          (*lineSession).enter,
	keyAltEnter:       (*lineSession).insertNewline,
	keyCtrlJ:          (*lineSession).insertNewline,
	keyCtrlC:          (*lineSession).discardLine,
	keyCtrlR:          (*lineSession).startSearch,
	keyCtrlA:          (*lineSession).moveToStart,
	keyHome:           (*lineSession).moveToStart,
	keyCtrlE:          (*lineSession).moveToEnd,
	keyEnd:            (*lineSession).moveToEnd,
	keyCtrlB:          (*lineSession).moveLeft,
	keyLeft:           (*lineSession).moveLeft,
	keyCtrlF:          (*lineSession).moveRight,
	keyRight:          (*lineSession).moveRight,
	keyAltLeft:        (*lineSession).moveWordLeft,
	keyAltRight:       (*lineSession).moveWordRight,
	keyUp:             (*lineSession).moveUp,
	keyDown:           (*lineSession).moveDown,
	keyBackspace:      (*lineSession).deleteLeft,
	keyDelete:         (*lineSession).deleteRight,
	keyCtrlU:          (*lineSession).killToStart,
	keyCtrlK:          (*lineSession).killToEnd,
	keyCtrlW:          (*lineSession).killWordLeft,
	keyAltBackspace:   (*lineSession).killWordLeft,
	keyAltD:           (*lineSession).killWordRight,
	keyCtrlY:          (*lineSession).yankLatest,
	keyAltY:           (*lineSession).yankOlder,
	keyCtrlUnderscore: (*lineSession).undoEdit,
}

type yank struct {
	active     bool
	start, end int
	steps      int
}

func (s *lineSession) handleInsertKey(ev keyEvent) bool {
	switch ev.kind {
	case keyRune:
		return s.typeRune(ev.r)
	case keyTab:
		return s.complete(1)
	case keyShiftTab:
		return s.complete(-1)
	case keyEsc:
		return s.escape()
	case keyCtrlL:
		return s.clearTerminal()
	case keyCtrlD:
		return s.deleteOrEndInput()
	}
	action, bound := insertKeys[ev.kind]
	if !bound {
		return false
	}
	s.menu.close()
	return action(s)
}

func (s *lineSession) typeRune(r rune) bool {
	s.menu.close()
	s.keepAbbreviation = false
	s.undo.push(s.line)
	if r == ' ' {
		s.line, _ = s.line.withAbbreviationExpanded(s.editor.config.AbbrevFunc)
	}
	s.line.insert([]rune{r})
	return true
}

func (s *lineSession) insertNewline() bool {
	s.keepAbbreviation = false
	s.undo.push(s.line)
	s.line.insert([]rune{'\n'})
	return true
}

func (s *lineSession) enter() bool {
	if s.editor.config.NeedsContinuation(s.line.text()) {
		return s.insertNewline()
	}
	if !s.keepAbbreviation {
		s.line, _ = s.line.withAbbreviationExpanded(s.editor.config.AbbrevFunc)
	}
	return s.submit()
}

func (s *lineSession) escape() bool {
	if s.menu.isOpen() {
		s.line = s.menu.original
		s.undo.discard(s.line)
		s.menu.close()
		return true
	}
	if !s.editor.config.ViMode {
		return false
	}
	s.vi.mode = viNormal
	return s.moveInViNormal(s.line.cursor - 1)
}

func (s *lineSession) discardLine() bool {
	s.editor.screen.erase()
	return s.interrupt()
}

func (s *lineSession) deleteOrEndInput() bool {
	if len(s.line.runes) == 0 {
		s.editor.screen.erase()
		return s.endInput()
	}
	if s.line.atEnd() {
		return false
	}
	s.menu.close()
	return s.deleteRight()
}

func (s *lineSession) moveToStart() bool {
	s.line.cursor = 0
	return true
}

func (s *lineSession) moveToEnd() bool {
	if s.line.atEnd() {
		return s.acceptSuggestion()
	}
	s.line.cursor = len(s.line.runes)
	return true
}

func (s *lineSession) moveLeft() bool {
	if s.line.cursor > 0 {
		s.line.cursor--
	}
	return true
}

func (s *lineSession) moveRight() bool {
	if s.line.atEnd() {
		return s.acceptSuggestion()
	}
	s.line.cursor++
	return true
}

func (s *lineSession) moveWordLeft() bool {
	s.line.cursor = wordLeft(s.line.runes, s.line.cursor)
	return true
}

func (s *lineSession) moveWordRight() bool {
	if s.line.atEnd() {
		return s.acceptSuggestedWord()
	}
	s.line.cursor = wordRight(s.line.runes, s.line.cursor)
	return true
}

func (s *lineSession) moveUp() bool {
	return s.line.moveRow(-1) || s.recallPrevious()
}

func (s *lineSession) moveDown() bool {
	return s.line.moveRow(1) || s.recallNext()
}

func (s *lineSession) acceptSuggestion() bool {
	if suggestion := s.suggestion(); suggestion != "" {
		s.undo.push(s.line)
		s.line = newLineBuffer(suggestion)
	}
	return true
}

func (s *lineSession) acceptSuggestedWord() bool {
	if suggestion := []rune(s.suggestion()); len(suggestion) > 0 {
		s.undo.push(s.line)
		s.line.insert(suggestion[s.line.cursor:wordRight(suggestion, s.line.cursor)])
	}
	return true
}

func (s *lineSession) deleteLeft() bool {
	if s.line.cursor > 0 {
		s.undo.push(s.line)
		s.line.cut(s.line.cursor-1, s.line.cursor)
	}
	return true
}

func (s *lineSession) deleteRight() bool {
	if !s.line.atEnd() {
		s.undo.push(s.line)
		s.line.cut(s.line.cursor, s.line.cursor+1)
	}
	return true
}

func (s *lineSession) killToStart() bool {
	return s.kill(0, s.line.cursor)
}

func (s *lineSession) killToEnd() bool {
	return s.kill(s.line.cursor, len(s.line.runes))
}

func (s *lineSession) killWordLeft() bool {
	return s.kill(wordLeft(s.line.runes, s.line.cursor), s.line.cursor)
}

func (s *lineSession) killWordRight() bool {
	return s.kill(s.line.cursor, wordRight(s.line.runes, s.line.cursor))
}

func (s *lineSession) kill(start, end int) bool {
	if start < end {
		s.undo.push(s.line)
		s.editor.kills.push(s.line.cut(start, end))
	}
	return true
}

func (s *lineSession) yankLatest() bool {
	text := s.editor.kills.latest()
	if text == "" {
		return true
	}
	s.undo.push(s.line)
	start := s.line.cursor
	s.line.insert([]rune(text))
	s.yank = yank{active: true, start: start, end: s.line.cursor}
	return true
}

func (s *lineSession) yankOlder() bool {
	if !s.yank.active {
		return true
	}
	s.undo.push(s.line)
	s.yank.steps++
	s.line.replace(s.yank.start, s.yank.end, []rune(s.editor.kills.back(s.yank.steps)))
	s.yank.end = s.line.cursor
	return true
}

func (s *lineSession) undoEdit() bool {
	if line, ok := s.undo.pop(); ok {
		s.line = line
		s.keepAbbreviation = true
	}
	return true
}
