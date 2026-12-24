package repl

const (
	maxUndoSteps = 64
	maxUndoBytes = 1 << 20
	bytesPerRune = 4
)

type undoStack struct {
	done      []lineBuffer
	undone    []lineBuffer
	doneBytes int
}

func (u *undoStack) push(line lineBuffer) {
	if n := len(u.done); n > 0 && u.done[n-1].equal(line) {
		return
	}
	u.record(line)
	u.undone = nil
	for len(u.done) > maxUndoSteps || (u.doneBytes > maxUndoBytes && len(u.done) > 1) {
		u.doneBytes -= len(u.done[0].runes) * bytesPerRune
		u.done = append([]lineBuffer(nil), u.done[1:]...)
	}
}

func (u *undoStack) record(line lineBuffer) {
	u.done = append(u.done, line)
	u.doneBytes += len(line.runes) * bytesPerRune
}

func (u *undoStack) pop() (lineBuffer, bool) {
	if len(u.done) == 0 {
		return lineBuffer{}, false
	}
	top := u.done[len(u.done)-1]
	u.done = u.done[:len(u.done)-1]
	u.doneBytes -= len(top.runes) * bytesPerRune
	return top, true
}

func (u *undoStack) discard(line lineBuffer) {
	if n := len(u.done); n > 0 && u.done[n-1].equal(line) {
		u.pop()
	}
}

func (u *undoStack) undo(current lineBuffer) (lineBuffer, bool) {
	previous, ok := u.pop()
	if !ok {
		return lineBuffer{}, false
	}
	u.undone = append(u.undone, current)
	return previous, true
}

func (u *undoStack) redo(current lineBuffer) (lineBuffer, bool) {
	if len(u.undone) == 0 {
		return lineBuffer{}, false
	}
	next := u.undone[len(u.undone)-1]
	u.undone = u.undone[:len(u.undone)-1]
	u.record(current)
	return next, true
}
