package repl

import (
	"bufio"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func keysFrom(input string) *keyReader {
	return &keyReader{buffered: bufio.NewReader(strings.NewReader(input))}
}

func TestNextKey_ByteSequences_AreDecoded(t *testing.T) {
	cases := map[string]keyKind{
		"\r":         keyEnter,
		"\n":         keyCtrlJ,
		"\x1b\r":     keyAltEnter,
		"\x1b\n":     keyAltEnter,
		"\x1b[A":     keyUp,
		"\x1bOA":     keyUp,
		"\x1bOF":     keyEnd,
		"\x1b[1~":    keyHome,
		"\x1b[3~":    keyDelete,
		"\x1b[Z":     keyShiftTab,
		"\x1b[1;3C":  keyAltRight,
		"\x1bf":      keyAltRight,
		"\x1b\x1b[D": keyAltLeft,
		"\x1b\x7f":   keyAltBackspace,
		"\x1bq":      keyEsc,
		"\x1b[99~":   keyNone,
		"\x1bOz":     keyNone,
		"\x00":       keyNone,
		"\x1f":       keyCtrlUnderscore,
	}
	for input, want := range cases {
		k := keysFrom(input + "z")
		if got, err := k.next(); err != nil || got.kind != want {
			t.Errorf("next(%q) = %+v, %v, want kind %d", input, got, err, want)
		}
		if got, err := k.next(); err != nil || got.r != 'z' {
			t.Errorf("key after %q = %+v, %v, want 'z'", input, got, err)
		}
	}
}

func TestNextKey_EscWithoutFollowingBytes_ReturnsPromptly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("input polling is not available")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	k := newKeyReader(r)

	if _, err := w.WriteString("\x1b"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if got, err := k.next(); err != nil || got.kind != keyEsc {
		t.Fatalf("next = %+v, %v, want Esc", got, err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Esc took %v", elapsed)
	}
	if _, err := w.WriteString("\x1b[A"); err != nil {
		t.Fatal(err)
	}
	if got, err := k.next(); err != nil || got.kind != keyUp {
		t.Fatalf("next = %+v, %v, want Up", got, err)
	}
}

func TestNextKey_BracketedPaste_NormalizesNewlines(t *testing.T) {
	k := keysFrom(keysPasteStart + "echo one\r\necho two\recho \x1b[31mthree" + keysPasteEnd + "x")
	got, err := k.next()
	if want := "echo one\necho two\necho \x1b[31mthree"; err != nil || got.paste != want || got.kind != keyNone {
		t.Fatalf("next = %+v, %v, want paste %q", got, err, want)
	}
	if got, err := k.next(); err != nil || got.r != 'x' {
		t.Fatalf("key after paste = %+v, %v, want 'x'", got, err)
	}
}

func TestNextKey_OversizedPaste_IsCappedAndConsumed(t *testing.T) {
	k := keysFrom(keysPasteStart + strings.Repeat("a", maxPasteBytes+1024) + keysPasteEnd + "z")
	got, err := k.next()
	if err != nil || len(got.paste) != maxPasteBytes {
		t.Fatalf("paste of %d bytes, %v, want %d", len(got.paste), err, maxPasteBytes)
	}
	if got, err := k.next(); err != nil || got.r != 'z' {
		t.Fatalf("key after paste = %+v, %v, want 'z'", got, err)
	}
}
