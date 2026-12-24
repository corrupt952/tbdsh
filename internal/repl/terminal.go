package repl

import (
	"os"
	"sync"

	"golang.org/x/term"
)

type rawTerminal struct {
	fd    int
	state *term.State
	out   *os.File
}

var activeTerminal struct {
	sync.Mutex
	raw *rawTerminal
}

func enterRawMode(in, out *os.File) (*rawTerminal, error) {
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	raw := &rawTerminal{fd: fd, state: state, out: out}
	activeTerminal.Lock()
	activeTerminal.raw = raw
	activeTerminal.Unlock()
	_, _ = out.WriteString(ansiEnablePaste)
	return raw, nil
}

func (r *rawTerminal) leave() {
	activeTerminal.Lock()
	if activeTerminal.raw == r {
		activeTerminal.raw = nil
	}
	activeTerminal.Unlock()
	r.restore()
}

func (r *rawTerminal) restore() {
	_, _ = r.out.WriteString(ansiDisablePaste)
	_ = term.Restore(r.fd, r.state)
}

func RestoreActiveTerminal() {
	activeTerminal.Lock()
	raw := activeTerminal.raw
	activeTerminal.raw = nil
	activeTerminal.Unlock()
	if raw != nil {
		raw.restore()
	}
}
