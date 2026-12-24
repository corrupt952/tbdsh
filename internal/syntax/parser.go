package syntax

import (
	"errors"
	"fmt"
	"strings"
)

const (
	keywordIf      = "if"
	keywordElse    = "else"
	keywordWhile   = "while"
	keywordFor     = "for"
	keywordIn      = "in"
	keywordFn      = "fn"
	keywordDef     = "def"
	keywordTry     = "try"
	keywordCatch   = "catch"
	keywordLet     = "let"
	keywordSandbox = "sandbox"
	keywordExport  = "export"
	keywordAlias   = "alias"
	keywordAbbr    = "abbr"
)

func Keywords() []string {
	return []string{
		keywordIf, keywordElse, keywordWhile, keywordFor, keywordIn,
		keywordFn, keywordDef, keywordTry, keywordCatch, keywordLet,
	}
}

type parser struct {
	lex             lexer
	beforeLookahead lexer
	lookahead       token
	lookaheadRole   braceRole
	hasToken        bool
	end             int
	inCondition     bool
}

func newParser(src string) *parser {
	return &parser{lex: lexer{cursor: newCursor(src)}}
}

func Parse(src string) (*Program, error) {
	stmts, err := newParser(src).parseStatements(tokEOF)
	return &Program{Stmts: stmts}, err
}

func NeedsContinuation(src string) bool {
	p := newParser(src)
	_, err := p.parseStatements(tokEOF)
	if err == nil {
		return p.lex.endsWithBackslash
	}
	var syntaxErr *SyntaxError
	return errors.As(err, &syntaxErr) && syntaxErr.Incomplete
}

func (p *parser) peek() token {
	return p.peekAs(braceMayOpenBlock)
}

func (p *parser) peekAs(role braceRole) token {
	if p.hasToken && p.lookaheadRole != role && strings.HasPrefix(p.lex.src[p.lookahead.pos.Offset:], "{") {
		p.lex, p.hasToken = p.beforeLookahead, false
	}
	if !p.hasToken {
		p.beforeLookahead = p.lex
		p.lookahead, p.lookaheadRole = p.lex.next(role), role
		p.hasToken = true
	}
	return p.lookahead
}

func (p *parser) readName() string {
	p.lex.skipBlanks()
	if !isIdentStart(p.lex.peek()) {
		return ""
	}
	start := p.lex.pos
	p.lex.skipWhile(isIdentChar)
	p.end = p.lex.pos
	return p.lex.src[start:p.lex.pos]
}

func (p *parser) next() token {
	tok := p.lookahead
	if !p.hasToken {
		tok = p.peek()
	}
	p.hasToken = false
	p.end = tok.end
	return tok
}

func (p *parser) skipNewlines() {
	for p.peek().kind == tokNewline {
		p.next()
	}
}

func (p *parser) unexpected(tok token, msg string) error {
	if tok.kind == tokInvalid {
		return tok.err
	}
	return &SyntaxError{Pos: tok.pos, Msg: msg, Incomplete: tok.kind == tokLBrace && p.lex.blockIsOpen()}
}

func (l lexer) blockIsOpen() bool {
	_, err := l.readShellSource('}', l.at(), "'{' block")
	return err != nil
}

func (p *parser) parseStatements(stop tokenKind) ([]Stmt, error) {
	var stmts []Stmt
	for {
		switch tok := p.peek(); tok.kind {
		case tokNewline, tokSemi:
			p.next()
			continue
		case stop:
			return stmts, nil
		case tokEOF:
			return stmts, unterminated(tok.pos, "'{' block")
		}
		stmt, err := p.parseList()
		if err != nil {
			return stmts, err
		}
		if err := p.checkStatementEnd(stop); err != nil {
			return stmts, err
		}
		stmts = append(stmts, stmt)
	}
}

func (p *parser) checkStatementEnd(stop tokenKind) error {
	endsItself := p.end > 0 && (p.lex.src[p.end-1] == '}' || p.lex.src[p.end-1] == '&')
	switch tok := p.peek(); tok.kind {
	case tokNewline, tokSemi, tokEOF, stop:
		return nil
	case tokWord:
		if endsItself {
			return nil
		}
		return p.unexpected(tok, fmt.Sprintf("unexpected token %q", tok.raw))
	default:
		return p.unexpected(tok, fmt.Sprintf("unexpected token %q", tok.raw))
	}
}

func (p *parser) parseBlock(expected string) ([]Stmt, error) {
	open := p.peekAs(braceOpensBlock)
	if open.kind != tokLBrace {
		return nil, p.unexpected(open, expected)
	}
	p.next()
	outerCondition := p.inCondition
	p.inCondition = false
	p.lex.openBlocks++
	stmts, err := p.parseStatements(tokRBrace)
	p.inCondition = outerCondition
	if err != nil {
		return nil, err
	}
	p.next()
	p.lex.openBlocks--
	return stmts, nil
}

func (p *parser) parseList() (Stmt, error) {
	left, err := p.parseStatement()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAndAnd || p.peek().kind == tokOrOr {
		operator := p.next()
		if err := p.continueAfter(operator); err != nil {
			return nil, err
		}
		right, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		left = &ListStmt{Left: left, Op: operator.raw, Right: right}
	}
	return left, nil
}

func (p *parser) parseStatement() (Stmt, error) {
	switch p.peek().raw {
	case keywordIf:
		return p.parseIf()
	case keywordWhile:
		return p.parseWhile()
	case keywordFor:
		return p.parseFor()
	case keywordFn, keywordDef:
		return p.parseFn()
	case keywordTry:
		return p.parseTry()
	case keywordLet:
		return p.parseLet()
	case keywordExport:
		return p.parseExport()
	case keywordSandbox:
		if stmt, err := p.parseSandbox(); stmt != nil || err != nil {
			return stmt, err
		}
	case keywordAlias, keywordAbbr:
		if stmt := p.parseAlias(); stmt != nil {
			return stmt, nil
		}
	}
	pl, err := p.parsePipeline()
	if err != nil {
		return nil, err
	}
	return &PipelineStmt{Pipeline: pl}, nil
}

func (p *parser) parseIf() (Stmt, error) {
	p.next()
	stmt := &IfStmt{}
	var err error
	if stmt.Cond, err = p.parseCondition(keywordIf); err != nil {
		return nil, err
	}
	p.skipNewlines()
	if stmt.Body, err = p.parseBlock("expected '{' after if condition"); err != nil {
		return nil, err
	}
	if p.peek().raw != keywordElse {
		return stmt, nil
	}
	p.next()
	if p.peek().raw == keywordIf {
		nested, err := p.parseIf()
		stmt.ElseBody = []Stmt{nested}
		return stmt, err
	}
	stmt.ElseBody, err = p.parseBlock("expected '{' or 'if' after else")
	return stmt, err
}

func (p *parser) parseWhile() (Stmt, error) {
	p.next()
	stmt := &WhileStmt{}
	var err error
	if stmt.Cond, err = p.parseCondition(keywordWhile); err != nil {
		return nil, err
	}
	p.skipNewlines()
	stmt.Body, err = p.parseBlock("expected '{' after while condition")
	return stmt, err
}

func (p *parser) parseFor() (Stmt, error) {
	p.next()
	stmt := &ForStmt{Var: p.readName()}
	if stmt.Var == "" {
		return nil, p.unexpected(p.peek(), "expected loop variable name after 'for'")
	}
	if in := p.peek(); in.raw != keywordIn {
		return nil, p.unexpected(in, "expected 'in' after loop variable")
	}
	p.next()
	for p.peek().kind == tokWord {
		stmt.Items = append(stmt.Items, p.next().word)
	}
	p.skipNewlines()
	var err error
	stmt.Body, err = p.parseBlock("expected '{' to start for-loop body")
	return stmt, err
}

func (p *parser) parseFn() (Stmt, error) {
	keyword := p.next()
	stmt := &FnStmt{Name: p.readName()}
	if stmt.Name == "" {
		return nil, p.unexpected(p.peek(), fmt.Sprintf("expected function name after %q", keyword.raw))
	}
	var err error
	if stmt.Params, err = p.parseParams(); err != nil {
		return nil, err
	}
	p.skipNewlines()
	stmt.Body, err = p.parseBlock("expected '{' to start function body")
	return stmt, err
}

func (p *parser) parseParams() ([]string, error) {
	var params []string
	p.lex.skipBlanks()
	if p.lex.peek() != '(' {
		for name := p.readName(); name != ""; name = p.readName() {
			params = append(params, name)
		}
		return params, nil
	}
	open := p.lex.at()
	p.lex.advance()
	for {
		p.lex.skipWhile(isSpace)
		if p.lex.peek() == ')' {
			p.lex.advance()
			return params, nil
		}
		if p.lex.eof() {
			return nil, unterminated(open, "parameter list")
		}
		at := p.lex.at()
		name := p.readName()
		if name == "" {
			return nil, &SyntaxError{Pos: at, Msg: "expected parameter name"}
		}
		params = append(params, name)
		p.lex.skipWhile(isSpace)
		if p.lex.peek() == ',' {
			p.lex.advance()
		}
	}
}

func (p *parser) parseTry() (Stmt, error) {
	p.next()
	stmt := &TryStmt{}
	var err error
	if stmt.Body, err = p.parseBlock("expected '{' after 'try'"); err != nil {
		return nil, err
	}
	if tok := p.peek(); tok.raw != keywordCatch {
		return nil, p.unexpected(tok, "expected 'catch' after try block")
	}
	p.next()
	stmt.CatchVar = p.readName()
	stmt.CatchBody, err = p.parseBlock("expected '{' after 'catch'")
	return stmt, err
}

func (p *parser) parseLet() (Stmt, error) {
	p.next()
	name := p.readName()
	if name == "" {
		return nil, &SyntaxError{Pos: p.lex.at(), Msg: "expected variable name after 'let'"}
	}
	p.lex.skipBlanks()
	if p.lex.peek() != '=' || p.lex.peekAt(1) == '=' {
		return nil, &SyntaxError{Pos: p.lex.at(), Msg: "expected '=' after variable name in let statement"}
	}
	p.lex.advance()
	first := p.peek()
	pl, err := p.parsePipeline()
	if err != nil {
		return nil, err
	}
	if pl.Background {
		return nil, &SyntaxError{Pos: first.pos, Msg: "a let statement cannot run in the background"}
	}
	return &LetStmt{Name: name, Pipeline: pl}, nil
}

func (p *parser) parseSandbox() (Stmt, error) {
	beforeSandbox := *p
	p.next()
	stmt := &SandboxStmt{}
	for isReadOnlyFlag(p.peek().raw) {
		stmt.ReadOnly = true
		p.next()
	}
	if p.peekAs(braceOpensBlock).kind != tokLBrace {
		*p = beforeSandbox
		return nil, nil
	}
	var err error
	if stmt.Body, err = p.parseBlock(""); err != nil {
		return nil, err
	}
	return stmt, nil
}

func isReadOnlyFlag(word string) bool {
	return word == "--ro" || word == "-ro" || word == "--read-only"
}

func (p *parser) parseExport() (Stmt, error) {
	p.next()
	stmt := &ExportStmt{}
	for p.peek().kind == tokWord {
		tok := p.next()
		if assignment, ok := splitAssignment(tok.word); ok {
			stmt.Assignments = append(stmt.Assignments, assignment)
			stmt.HasValue = true
		} else if isIdentifier(tok.raw) {
			stmt.Assignments = append(stmt.Assignments, Assignment{Key: tok.raw})
		} else {
			return nil, p.unexpected(tok, fmt.Sprintf("expected KEY=VAL or VAR in export, got %q", tok.raw))
		}
	}
	if len(stmt.Assignments) == 0 {
		return nil, p.unexpected(p.peek(), "expected KEY=VAL or VAR after 'export'")
	}
	return stmt, nil
}

func (p *parser) parseAlias() Stmt {
	beforeAlias := *p
	keyword := p.next()
	assignment, ok := splitAssignment(p.next().word)
	if !ok || p.peek().kind == tokWord {
		*p = beforeAlias
		return nil
	}
	return &AliasStmt{Kind: keyword.raw, Name: assignment.Key, Value: assignment.Value}
}
