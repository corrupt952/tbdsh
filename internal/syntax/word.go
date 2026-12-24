package syntax

import (
	"fmt"
	"strings"
)

type WordPartKind int

const (
	PartLiteral WordPartKind = iota
	PartVar
	PartParamExp
	PartCmdSub
	PartArith
	PartProcSubIn
	PartProcSubOut
)

type WordPart struct {
	Kind   WordPartKind
	Text   string
	Quoted bool
}

type Word struct {
	Pos       Position
	Raw       string
	Parts     []WordPart
	HasTilde  bool
	HasBraces bool
}

type Assignment struct {
	Key   string
	Value Word
}

func LiteralWord(text string) Word {
	return literalWordAt(Position{}, text)
}

func literalWordAt(pos Position, text string) Word {
	return Word{Pos: pos, Raw: text, Parts: []WordPart{{Kind: PartLiteral, Text: text, Quoted: true}}}
}

func (w Word) HasProcessSubstitution() bool {
	for _, part := range w.Parts {
		if part.Kind == PartProcSubIn || part.Kind == PartProcSubOut {
			return true
		}
	}
	return false
}

func (w Word) IsAssignment() bool {
	_, ok := splitAssignment(w)
	return ok
}

func ParseWord(src string) (Word, error) {
	c := newCursor(src)
	word, err := c.readWord(isMetacharacter)
	if err == nil && !c.eof() {
		err = &SyntaxError{Pos: c.at(), Msg: fmt.Sprintf("unexpected %q in word", c.peek())}
	}
	return word, err
}

func ParseText(src string, insideDoubleQuotes bool) (Word, error) {
	c := newCursor(src)
	if !insideDoubleQuotes {
		return c.readWord(func(byte) bool { return false })
	}
	word := Word{Raw: src}
	for !c.eof() {
		parts, _, err := c.readInterpolated('"', doubleQuoteEscapes)
		if err != nil {
			return word, err
		}
		word.Parts = append(word.Parts, parts...)
	}
	return word, nil
}

func isMetacharacter(b byte) bool {
	return isSpace(b) || strings.IndexByte(";|&<>()", b) >= 0
}

func (c *cursor) readWord(stop func(byte) bool) (Word, error) {
	word := Word{Pos: c.at()}
	var literal strings.Builder
	add := func(part WordPart) {
		if literal.Len() > 0 {
			word.Parts = append(word.Parts, WordPart{Kind: PartLiteral, Text: literal.String()})
			literal.Reset()
		}
		if part != (WordPart{}) {
			word.Parts = append(word.Parts, part)
		}
	}
	openBraces := 0
	for !c.eof() {
		b := c.peek()
		if c.hasPrefix("<(") || c.hasPrefix(">(") {
			part, err := c.readProcessSubstitution()
			if err != nil {
				return word, err
			}
			add(part)
			continue
		}
		if stop(b) || (b == '}' && openBraces == 0 && c.braceClosesBlock()) {
			break
		}
		if c.skipLineContinuation() {
			continue
		}
		switch {
		case b == '{':
			openBraces++
			word.HasBraces = word.HasBraces || c.braceExpansionEnd() > 0
			literal.WriteByte(c.advance())
		case b == '}':
			if openBraces > 0 {
				openBraces--
			}
			literal.WriteByte(c.advance())
		case b == '\\':
			c.advance()
			if c.eof() {
				c.endsWithBackslash = true
				continue
			}
			if strings.IndexByte("*?[~", c.peek()) >= 0 {
				add(WordPart{Kind: PartLiteral, Text: string(rune(c.advance())), Quoted: true})
				continue
			}
			literal.WriteByte(c.advance())
		case b == '\'':
			text, err := c.readSingleQuoted()
			if err != nil {
				return word, err
			}
			add(WordPart{Kind: PartLiteral, Text: text, Quoted: true})
		case c.hasPrefix("$'"):
			text, err := c.readAnsiCQuoted()
			if err != nil {
				return word, err
			}
			add(WordPart{Kind: PartLiteral, Text: text, Quoted: true})
		case b == '"':
			parts, err := c.readDoubleQuoted()
			if err != nil {
				return word, err
			}
			for _, part := range parts {
				add(part)
			}
		case b == '$':
			part, err := c.readExpansion(false)
			if err != nil {
				return word, err
			}
			add(part)
		default:
			literal.WriteByte(c.advance())
		}
	}
	add(WordPart{})
	word.Raw = c.src[word.Pos.Offset:c.pos]
	word.HasTilde = startsWithTilde(word.Parts)
	return word, nil
}

func (c *cursor) readProcessSubstitution() (WordPart, error) {
	open := c.at()
	kind, what := PartProcSubIn, "process substitution <("
	if c.peek() == '>' {
		kind, what = PartProcSubOut, "process substitution >("
	}
	c.skip(2)
	text, err := c.readShellSource(')', open, what)
	return WordPart{Kind: kind, Text: text}, err
}

func startsWithTilde(parts []WordPart) bool {
	if len(parts) == 0 || parts[0].Kind != PartLiteral || parts[0].Quoted {
		return false
	}
	return parts[0].Text == "~" || strings.HasPrefix(parts[0].Text, "~/")
}

func (c *cursor) braceClosesBlock() bool {
	if c.openBlocks == 0 {
		return false
	}
	rest := c.src[c.pos+1:]
	return rest == "" || rest[0] == '}' || isMetacharacter(rest[0]) ||
		startsWithName(rest, keywordElse) || startsWithName(rest, keywordCatch)
}

func startsWithName(src, name string) bool {
	return strings.HasPrefix(src, name) && (len(src) == len(name) || !isIdentChar(src[len(name)]))
}

func (c *cursor) readBlockWord() (Word, error) {
	open := c.at()
	c.advance()
	if _, err := c.readShellSource('}', open, "'{' block"); err != nil {
		return Word{}, err
	}
	return literalWordAt(open, c.src[open.Offset:c.pos]), nil
}

func (c cursor) braceExpansionEnd() int {
	expands := false
	for depth := 0; !c.eof(); {
		switch b := c.peek(); {
		case b == '{':
			depth++
			c.advance()
		case b == '}':
			depth--
			c.advance()
			if depth == 0 && expands {
				return c.pos
			}
			if depth == 0 {
				return 0
			}
		case b == ',' || c.hasPrefix(".."):
			expands = true
			c.advance()
		case isMetacharacter(b):
			return 0
		default:
			if c.skipUnit(false) != nil {
				return 0
			}
		}
	}
	return 0
}

func splitAssignment(w Word) (Assignment, bool) {
	eq := strings.IndexByte(w.Raw, '=')
	if eq <= 0 || !isIdentifier(w.Raw[:eq]) {
		return Assignment{}, false
	}
	first := w.Parts[0]
	if first.Kind != PartLiteral || first.Quoted || !strings.HasPrefix(first.Text, w.Raw[:eq+1]) {
		return Assignment{}, false
	}
	var parts []WordPart
	if rest := first.Text[eq+1:]; rest != "" {
		parts = append(parts, WordPart{Kind: PartLiteral, Text: rest})
	}
	parts = append(parts, w.Parts[1:]...)
	return Assignment{
		Key: w.Raw[:eq],
		Value: Word{
			Pos:      Position{Line: w.Pos.Line, Col: w.Pos.Col + eq + 1, Offset: w.Pos.Offset + eq + 1},
			Raw:      w.Raw[eq+1:],
			Parts:    parts,
			HasTilde: startsWithTilde(parts),
		},
	}, true
}
