package repl

import (
	"bufio"
	"os"
	"strings"
)

type keyKind int

const (
	keyNone keyKind = iota
	keyRune
	keyEnter
	keyAltEnter
	keyBackspace
	keyAltBackspace
	keyDelete
	keyTab
	keyShiftTab
	keyEsc
	keyUp
	keyDown
	keyLeft
	keyRight
	keyAltLeft
	keyAltRight
	keyHome
	keyEnd
	keyCtrlA
	keyCtrlB
	keyCtrlC
	keyCtrlD
	keyCtrlE
	keyCtrlF
	keyCtrlG
	keyCtrlJ
	keyCtrlK
	keyCtrlL
	keyCtrlO
	keyCtrlR
	keyCtrlT
	keyCtrlU
	keyCtrlW
	keyCtrlY
	keyCtrlUnderscore
	keyAltD
	keyAltO
	keyAltT
	keyAltY
)

type keyEvent struct {
	kind  keyKind
	r     rune
	paste string
	then  *keyEvent
}

const (
	escapeTimeoutMs = 30
	maxPasteBytes   = 1 << 20
	pasteStart      = "200~"
	pasteEnd        = "\x1b[201~"
	maxCSIBytes     = 16
)

var controlKeys = map[rune]keyKind{
	'\r': keyEnter,
	'\n': keyCtrlJ,
	'\t': keyTab,
	0x7f: keyBackspace,
	0x08: keyBackspace,
	0x01: keyCtrlA,
	0x02: keyCtrlB,
	0x03: keyCtrlC,
	0x04: keyCtrlD,
	0x05: keyCtrlE,
	0x06: keyCtrlF,
	0x07: keyCtrlG,
	0x0b: keyCtrlK,
	0x0c: keyCtrlL,
	0x0f: keyCtrlO,
	0x12: keyCtrlR,
	0x14: keyCtrlT,
	0x15: keyCtrlU,
	0x17: keyCtrlW,
	0x19: keyCtrlY,
	0x1f: keyCtrlUnderscore,
}

var altKeys = map[byte]keyKind{
	'\r': keyAltEnter,
	'\n': keyAltEnter,
	0x7f: keyAltBackspace,
	0x08: keyAltBackspace,
	'b':  keyAltLeft,
	'f':  keyAltRight,
	'd':  keyAltD,
	'D':  keyAltD,
	'o':  keyAltO,
	't':  keyAltT,
	'T':  keyAltT,
	'y':  keyAltY,
	'Y':  keyAltY,
}

var ss3Keys = map[byte]keyKind{
	'A': keyUp,
	'B': keyDown,
	'C': keyRight,
	'D': keyLeft,
	'H': keyHome,
	'F': keyEnd,
}

var csiKeys = map[string]keyKind{
	"A":    keyUp,
	"B":    keyDown,
	"C":    keyRight,
	"D":    keyLeft,
	"H":    keyHome,
	"1~":   keyHome,
	"7~":   keyHome,
	"F":    keyEnd,
	"4~":   keyEnd,
	"8~":   keyEnd,
	"3~":   keyDelete,
	"Z":    keyShiftTab,
	"1;3D": keyAltLeft,
	"1;9D": keyAltLeft,
	"1;5D": keyAltLeft,
	"1;3C": keyAltRight,
	"1;9C": keyAltRight,
	"1;5C": keyAltRight,
}

type keyReader struct {
	source   *os.File
	buffered *bufio.Reader
}

func newKeyReader(source *os.File) *keyReader {
	return &keyReader{source: source, buffered: bufio.NewReaderSize(source, 4096)}
}

func (k *keyReader) readyWithin(timeoutMs int) bool {
	return k.buffered.Buffered() > 0 || waitInputReadable(int(k.source.Fd()), timeoutMs)
}

func (k *keyReader) next() (keyEvent, error) {
	r, _, err := k.buffered.ReadRune()
	if err != nil {
		return keyEvent{}, err
	}
	if r == 0x1b {
		return k.readEscape()
	}
	return decodeKey(r), nil
}

func decodeKey(r rune) keyEvent {
	if kind, ok := controlKeys[r]; ok {
		return keyEvent{kind: kind}
	}
	if r < 0x20 {
		return keyEvent{kind: keyNone}
	}
	return keyEvent{kind: keyRune, r: r}
}

func (k *keyReader) readEscape() (keyEvent, error) {
	if !k.readyWithin(escapeTimeoutMs) {
		return keyEvent{kind: keyEsc}, nil
	}
	b, err := k.buffered.ReadByte()
	if err != nil {
		return keyEvent{kind: keyEsc}, nil
	}
	switch b {
	case '[':
		return k.readCSI()
	case 'O':
		return k.readSS3(), nil
	case 0x1b:
		return k.readOptionArrow()
	}
	if kind, ok := altKeys[b]; ok {
		then := decodeKey(rune(b))
		return keyEvent{kind: kind, then: &then}, nil
	}
	return k.escapeThenNext()
}

func (k *keyReader) escapeThenNext() (keyEvent, error) {
	if err := k.buffered.UnreadByte(); err != nil {
		return keyEvent{}, err
	}
	r, _, err := k.buffered.ReadRune()
	if err != nil {
		return keyEvent{}, err
	}
	then := decodeKey(r)
	return keyEvent{kind: keyEsc, then: &then}, nil
}

func (k *keyReader) readOptionArrow() (keyEvent, error) {
	if k.buffered.Buffered() == 0 {
		return keyEvent{kind: keyEsc}, nil
	}
	b, err := k.buffered.ReadByte()
	if err != nil {
		return keyEvent{kind: keyEsc}, nil
	}
	if b != '[' {
		return k.escapeThenNext()
	}
	ev, err := k.readCSI()
	switch ev.kind {
	case keyLeft:
		ev.kind = keyAltLeft
	case keyRight:
		ev.kind = keyAltRight
	}
	return ev, err
}

func (k *keyReader) readSS3() keyEvent {
	if !k.readyWithin(escapeTimeoutMs) {
		return keyEvent{kind: keyAltO}
	}
	b, err := k.buffered.ReadByte()
	if err != nil {
		return keyEvent{kind: keyAltO}
	}
	return keyEvent{kind: ss3Keys[b]}
}

func (k *keyReader) readCSI() (keyEvent, error) {
	var seq []byte
	for len(seq) < maxCSIBytes {
		b, err := k.buffered.ReadByte()
		if err != nil {
			return keyEvent{kind: keyEsc}, nil
		}
		seq = append(seq, b)
		if b >= 0x40 && b <= 0x7e {
			break
		}
	}
	if string(seq) == pasteStart {
		pasted, err := k.readPaste()
		return keyEvent{paste: pasted}, err
	}
	return keyEvent{kind: csiKeys[string(seq)]}, nil
}

func (k *keyReader) readPaste() (string, error) {
	var content []byte
	tail := make([]byte, 0, len(pasteEnd))
	for {
		b, err := k.buffered.ReadByte()
		if err != nil {
			return "", err
		}
		tail = append(tail, b)
		if len(tail) < len(pasteEnd) {
			continue
		}
		if string(tail) == pasteEnd {
			return normalizeNewlines(string(content)), nil
		}
		if len(content) < maxPasteBytes {
			content = append(content, tail[0])
		}
		copy(tail, tail[1:])
		tail = tail[:len(tail)-1]
	}
}

func normalizeNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
