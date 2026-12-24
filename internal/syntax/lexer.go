package syntax

import "strings"

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokInvalid
	tokNewline
	tokSemi
	tokPipe
	tokOrOr
	tokAnd
	tokAndAnd
	tokLBrace
	tokRBrace
	tokLParen
	tokRParen
	tokRedirect
	tokHereDoc
	tokWord
)

type token struct {
	kind     tokenKind
	pos      Position
	end      int
	raw      string
	word     Word
	redirect RedirectKind
	hereDoc  hereDoc
	err      error
}

var operatorsLongestFirst = []struct {
	text     string
	kind     tokenKind
	redirect RedirectKind
}{
	{text: "2>&1", kind: tokRedirect, redirect: RedirErrToOut},
	{text: "1>&2", kind: tokRedirect, redirect: RedirOutToErr},
	{text: "&>>", kind: tokRedirect, redirect: RedirAllAppend},
	{text: "1>>", kind: tokRedirect, redirect: RedirAppend},
	{text: "2>>", kind: tokRedirect, redirect: RedirErrAppend},
	{text: ">&2", kind: tokRedirect, redirect: RedirOutToErr},
	{text: "<<<", kind: tokRedirect, redirect: RedirHereString},
	{text: "&>", kind: tokRedirect, redirect: RedirAllOut},
	{text: "1>", kind: tokRedirect, redirect: RedirOut},
	{text: "2>", kind: tokRedirect, redirect: RedirErrOut},
	{text: ">>", kind: tokRedirect, redirect: RedirAppend},
	{text: "<<", kind: tokHereDoc},
	{text: "||", kind: tokOrOr},
	{text: "&&", kind: tokAndAnd},
	{text: ">", kind: tokRedirect, redirect: RedirOut},
	{text: "<", kind: tokRedirect, redirect: RedirIn},
	{text: "|", kind: tokPipe},
	{text: "&", kind: tokAnd},
	{text: ";", kind: tokSemi},
	{text: "{", kind: tokLBrace},
	{text: "}", kind: tokRBrace},
	{text: "(", kind: tokLParen},
	{text: ")", kind: tokRParen},
	{text: "\n", kind: tokNewline},
}

type hereDocTarget struct {
	doc      hereDoc
	command  *Command
	redirect int
}

type lexer struct {
	cursor
	hereDocs []hereDocTarget
}

type braceRole int

const (
	braceMayOpenBlock braceRole = iota
	braceOpensBlock
	braceInArgument
)

func (l *lexer) next(role braceRole) token {
	l.skipBlanks()
	if l.peek() == '#' {
		l.skipComment()
	}
	tok := token{pos: l.at()}
	if l.eof() {
		if len(l.hereDocs) > 0 {
			return l.invalid(tok, l.hereDocs[0].doc.unterminated())
		}
		tok.end = l.pos
		return tok
	}
	if !l.atWord(role) {
		for _, op := range operatorsLongestFirst {
			if l.hasPrefix(op.text) {
				tok.kind, tok.raw, tok.redirect = op.kind, op.text, op.redirect
				return l.finishOperator(tok)
			}
		}
	}
	word, err := l.readWordToken(role)
	if err != nil {
		return l.invalid(tok, err)
	}
	tok.kind, tok.raw, tok.word, tok.end = tokWord, word.Raw, word, l.pos
	return tok
}

func (l *lexer) readWordToken(role braceRole) (Word, error) {
	if role == braceInArgument && l.peek() == '{' && l.standsAlone(1) {
		return l.readBlockWord()
	}
	if role == braceMayOpenBlock {
		for _, keyword := range []string{keywordElse, keywordTry, keywordCatch, keywordSandbox} {
			if l.hasPrefix(keyword + "{") {
				word := Word{Pos: l.at(), Raw: keyword, Parts: []WordPart{{Kind: PartLiteral, Text: keyword}}}
				l.skip(len(keyword))
				return word, nil
			}
		}
	}
	return l.readWord(isMetacharacter)
}

func (l *lexer) finishOperator(tok token) token {
	if tok.kind == tokHereDoc {
		doc, err := l.readHereDocStart()
		if err != nil {
			return l.invalid(tok, err)
		}
		tok.hereDoc, tok.end = doc, l.pos
		return tok
	}
	l.skip(len(tok.raw))
	tok.end = l.pos
	if tok.kind == tokNewline {
		if err := l.readPendingHereDocs(); err != nil {
			return l.invalid(tok, err)
		}
	}
	return tok
}

func (l *lexer) invalid(tok token, err error) token {
	tok.kind, tok.err, tok.end = tokInvalid, err, l.pos
	return tok
}

func (l *lexer) atWord(role braceRole) bool {
	switch l.peek() {
	case '<', '>':
		return l.peekAt(1) == '('
	case '{':
		return !l.braceOpensBlock(role)
	case '}':
		return !l.standsAlone(1) && !l.braceClosesBlock()
	}
	return false
}

func (l *lexer) braceOpensBlock(role braceRole) bool {
	switch {
	case role == braceOpensBlock:
		return true
	case role == braceInArgument || l.braceExpansionEnd() > 0:
		return false
	case l.hasPrefix("{}"):
		return l.standsAlone(2) && l.statementEndsAfter(2)
	}
	return true
}

func (l *lexer) standsAlone(length int) bool {
	return l.pos+length == len(l.src) || isMetacharacter(l.peekAt(length))
}

func (l lexer) statementEndsAfter(length int) bool {
	l.skip(length)
	l.skipBlanks()
	if l.eof() || strings.IndexByte("\n;&|)}#", l.peek()) >= 0 {
		return true
	}
	rest := l.src[l.pos:]
	return startsWithName(rest, keywordElse) || startsWithName(rest, keywordCatch)
}

func (l *lexer) readPendingHereDocs() error {
	pending := l.hereDocs
	l.hereDocs = nil
	for _, target := range pending {
		body, err := l.readHereDocBody(target.doc)
		if err != nil {
			return err
		}
		target.command.Redirects[target.redirect].Target = body
	}
	return nil
}
