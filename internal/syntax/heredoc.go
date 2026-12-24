package syntax

import (
	"fmt"
	"strings"
)

type hereDoc struct {
	pos       Position
	delimiter string
	quoted    bool
	stripTabs bool
}

func (d hereDoc) unterminated() error {
	return unterminated(d.pos, fmt.Sprintf("heredoc delimited by %q", d.delimiter))
}

func (c *cursor) readHereDocStart() (hereDoc, error) {
	doc := hereDoc{pos: c.at()}
	c.skip(len("<<"))
	if c.peek() == '-' {
		c.advance()
		doc.stripTabs = true
	}
	c.skipBlanks()
	at := c.at()
	word, err := c.readWord(isMetacharacter)
	if err != nil {
		return doc, err
	}
	if word.Raw == "" {
		return doc, &SyntaxError{Pos: at, Msg: `expected heredoc delimiter after "<<"`}
	}
	doc.quoted = strings.ContainsAny(word.Raw, `'"\`)
	for _, part := range word.Parts {
		doc.delimiter += part.Text
	}
	if doc.delimiter == "" {
		return doc, &SyntaxError{Pos: at, Msg: "empty heredoc delimiter"}
	}
	return doc, nil
}

func (c *cursor) readHereDocBody(doc hereDoc) (Word, error) {
	word := Word{Pos: c.at()}
	var body strings.Builder
	for !c.eof() {
		start := c.pos
		c.skipWhile(func(b byte) bool { return b != '\n' })
		line := c.src[start:c.pos]
		c.advance()
		newline := c.src[start+len(line) : c.pos]
		if doc.stripTabs {
			line = strings.TrimLeft(line, "\t")
		}
		if strings.TrimSuffix(line, "\r") == doc.delimiter {
			word.Raw = c.src[word.Pos.Offset:start]
			var err error
			word.Parts, err = doc.bodyParts(body.String(), word.Pos.Line)
			return word, err
		}
		body.WriteString(line + newline)
	}
	return Word{}, doc.unterminated()
}

func (d hereDoc) bodyParts(body string, firstLine int) ([]WordPart, error) {
	if d.quoted {
		return []WordPart{{Kind: PartLiteral, Text: body, Quoted: true}}, nil
	}
	c := newCursor(body)
	c.line = firstLine
	parts, _, err := c.readInterpolated(0, hereDocEscapes)
	if syntaxErr, ok := err.(*SyntaxError); ok {
		return nil, &SyntaxError{Pos: syntaxErr.Pos, Msg: syntaxErr.Msg + " in heredoc"}
	}
	return parts, nil
}
