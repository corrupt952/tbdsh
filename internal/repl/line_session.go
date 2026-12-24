package repl

import (
	"io"
	"os"
	"os/signal"
	"strings"
)

const continuationPrompt = ansiDim + "· " + ansiReset

type lineSession struct {
	editor *Editor
	prompt string
	line   lineBuffer
	undo   undoStack
	yank   yank
	menu   completionMenu
	search reverseSearch
	recall historyRecall
	vi     viState
	status asyncStatus

	keepAbbreviation bool
	promptMarkDue    bool
	resized          chan os.Signal
	outcome          *lineOutcome
}

type lineOutcome struct {
	line string
	err  error
}

func (e *Editor) newLineSession() *lineSession {
	s := &lineSession{
		editor:        e,
		promptMarkDue: e.config.OSCIntegration,
		resized:       make(chan os.Signal, 1),
	}
	notifyResize(s.resized)
	return s
}

func (s *lineSession) close() {
	signal.Stop(s.resized)
	s.status.stop()
}

func (s *lineSession) beginPrompt() {
	s.prompt = s.editor.config.PromptFunc()
	s.render()
	s.status.restart(s.editor.config.AsyncRightPromptFunc)
}

func (s *lineSession) nextKey() (keyEvent, error) {
	for supportsInputPoll && !s.editor.keys.readyWithin(redrawPollMs) {
		s.renderIfStale()
	}
	s.renderIfStale()
	return s.editor.keys.next()
}

func (s *lineSession) renderIfStale() {
	stale := s.status.poll()
	select {
	case <-s.resized:
		stale = true
	default:
	}
	if stale {
		s.render()
	}
}

func (s *lineSession) handleKey(ev keyEvent) (redraw bool) {
	if ev.kind != keyCtrlY && ev.kind != keyAltY {
		s.yank = yank{}
	}
	switch {
	case ev.paste != "":
		return s.insertPaste(ev.paste)
	case ev.then != nil && s.escapesBefore(ev):
		s.handleKey(keyEvent{kind: keyEsc})
		s.handleKey(*ev.then)
		return s.outcome == nil
	case s.search.active:
		return s.handleSearchKey(ev)
	case s.vi.mode == viNormal:
		return s.handleViNormalKey(ev)
	}
	return s.handleInsertKey(ev)
}

func (s *lineSession) escapesBefore(ev keyEvent) bool {
	switch {
	case s.search.active || s.menu.isOpen():
		return ev.kind == keyEsc
	case !s.editor.config.ViMode:
		return false
	}
	return s.vi.mode == viNormal || ev.kind == keyEsc
}

func (s *lineSession) insertPaste(text string) bool {
	s.menu.close()
	if s.search.active {
		s.search.query = append(s.search.query, []rune(strings.ReplaceAll(text, "\n", ""))...)
		s.updateMatches()
		return true
	}
	s.undo.push(s.line)
	s.line.insert([]rune(text))
	s.vi.pending, s.vi.find = 0, 0
	s.clampViCursor()
	return true
}

func (s *lineSession) handleReadError(err error) {
	if err != io.EOF {
		s.finish("", err)
		return
	}
	if len(s.line.runes) == 0 {
		s.endInput()
		return
	}
	s.editor.screen.leave("")
	s.finish(s.line.text(), nil)
}

func (s *lineSession) finish(line string, err error) {
	s.outcome = &lineOutcome{line: line, err: err}
}

func (s *lineSession) submit() bool {
	s.editor.screen.commit(s.inputRows(s.prompt))
	s.finish(s.line.text(), nil)
	return false
}

func (s *lineSession) endInput() bool {
	s.editor.screen.leave("")
	s.finish("", io.EOF)
	return false
}

func (s *lineSession) interrupt() bool {
	s.editor.screen.leave("^C")
	s.menu.close()
	s.line = lineBuffer{}
	s.undo = undoStack{}
	s.recall = historyRecall{}
	s.vi = viState{}
	s.keepAbbreviation = false
	s.beginPrompt()
	return false
}

func (s *lineSession) clearTerminal() bool {
	s.editor.screen.clearTerminal()
	return true
}

func (s *lineSession) setLine(text string) {
	s.line = newLineBuffer(text)
	s.clampViCursor()
}

func (s *lineSession) restoreLine(line lineBuffer, ok bool) bool {
	if ok {
		s.line = line
		s.clampViCursor()
	}
	return ok
}

func (s *lineSession) render() {
	screen := s.editor.screen
	if s.search.active {
		row := s.search.row(s.editor.config.CurrentDirFunc(), screen.columns())
		screen.paint([]string{row}, "", screenCursor{before: row})
		return
	}

	prompt := s.viIndicator() + s.prompt
	if s.promptMarkDue {
		s.promptMarkDue = false
		screen.write(formatWorkingDirMark(s.editor.config.CurrentDirFunc()) + oscPromptStart)
		prompt += oscPromptEnd
	}
	rows := s.inputRows(prompt)
	cursor := s.screenCursor(rows, prompt)
	rows[len(rows)-1] += s.ghost()
	if s.menu.isOpen() {
		rows = append(rows, s.menu.rows(screen.columns())...)
	}
	screen.paint(rows, s.rightPrompt(), cursor)
}

func (s *lineSession) inputRows(prompt string) []string {
	rows := strings.Split(s.editor.colors.highlight(showControls(s.line.text())), "\n")
	for i := range rows {
		rows[i] = rowPrompt(i, prompt) + rows[i]
	}
	return rows
}

func rowPrompt(row int, prompt string) string {
	if row == 0 {
		return prompt
	}
	return continuationPrompt
}

func (s *lineSession) screenCursor(rows []string, prompt string) screenCursor {
	row, offset := s.line.cursorRow()
	cursor := screenCursor{
		above:  rows[:row],
		before: rowPrompt(row, prompt) + showControls(string(s.line.rows()[row][:offset])),
	}
	if !s.line.atEnd() {
		cursor.next = []rune(showControls(string(s.line.runes[s.line.cursor])))[0]
	}
	return cursor
}

func (s *lineSession) ghost() string {
	if !s.line.atEnd() || s.menu.isOpen() || s.vi.mode == viNormal {
		return ""
	}
	suggestion := s.suggestion()
	if suggestion == "" {
		return ""
	}
	firstRow := strings.SplitN(suggestion[len(s.line.text()):], "\n", 2)[0]
	return ansiDim + showControls(firstRow) + ansiReset
}

func (s *lineSession) suggestion() string {
	return s.editor.history.suggest(s.line.text(), s.editor.config.CurrentDirFunc())
}

func (s *lineSession) rightPrompt() string {
	fixed := s.editor.config.RightPromptFunc()
	if fixed == "" || s.status.text == "" {
		return fixed + s.status.text
	}
	return fixed + " " + s.status.text
}
