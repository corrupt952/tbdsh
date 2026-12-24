package repl

type historyRecall struct {
	stepsBack int
	draft     string
}

func (s *lineSession) recallPrevious() bool {
	history := s.editor.history
	if s.recall.stepsBack == 0 {
		_ = history.sync()
	}
	if s.recall.stepsBack >= len(history.entries) {
		return false
	}
	if s.recall.stepsBack == 0 {
		s.recall.draft = s.line.text()
	}
	s.recall.stepsBack++
	s.setLine(history.entries[len(history.entries)-s.recall.stepsBack].Command)
	return true
}

func (s *lineSession) recallNext() bool {
	if s.recall.stepsBack == 0 {
		return false
	}
	s.recall.stepsBack--
	entries := s.editor.history.entries
	if s.recall.stepsBack > len(entries) {
		s.recall.stepsBack = len(entries)
	}
	if s.recall.stepsBack == 0 {
		s.setLine(s.recall.draft)
		return true
	}
	s.setLine(entries[len(entries)-s.recall.stepsBack].Command)
	return true
}
