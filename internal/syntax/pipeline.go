package syntax

import (
	"fmt"
	"strings"
)

func (p *parser) parsePipeline() (*Pipeline, error) {
	pl := &Pipeline{Negated: p.takeNegation()}
	for {
		if remote := pl.remoteSource(); remote != nil {
			op, err := p.parseRemoteOp()
			if err != nil {
				return nil, err
			}
			remote.Ops = append(remote.Ops, op)
		} else {
			cmd, err := p.parseCommand()
			if err != nil {
				return nil, err
			}
			pl.Commands = append(pl.Commands, cmd)
		}
		if p.peek().kind != tokPipe {
			break
		}
		if err := p.continueAfter(p.next()); err != nil {
			return nil, err
		}
	}
	if p.peek().kind == tokAnd {
		p.next()
		pl.Background = true
	}
	return pl, nil
}

func (pl *Pipeline) remoteSource() *RemoteQuery {
	if len(pl.Commands) != 1 {
		return nil
	}
	return pl.Commands[0].Remote
}

func (p *parser) takeNegation() bool {
	if p.peek().raw != "!" {
		return false
	}
	beforeNegation := *p
	p.next()
	if next := p.peek(); next.kind == tokLBrace || next.raw == "=" {
		*p = beforeNegation
		return false
	}
	return true
}

func (p *parser) continueAfter(operator token) error {
	p.skipNewlines()
	if tok := p.peek(); tok.kind == tokEOF {
		return &SyntaxError{Pos: tok.pos, Msg: fmt.Sprintf("expected a command after %q", operator.raw), Incomplete: true}
	}
	return nil
}

func ParseCommand(src string) (*Command, error) {
	p := newParser(src)
	p.skipNewlines()
	cmd, err := p.parseCommand()
	if err != nil {
		return nil, err
	}
	p.skipNewlines()
	if tok := p.peek(); tok.kind != tokEOF {
		return nil, p.unexpected(tok, fmt.Sprintf("expected a single command, got %q", tok.raw))
	}
	return cmd, nil
}

func (p *parser) parseCommand() (*Command, error) {
	cmd := &Command{}
	for {
		role := braceMayOpenBlock
		if len(cmd.Args) > 0 && !p.inCondition {
			role = braceInArgument
		}
		switch tok := p.peekAs(role); tok.kind {
		case tokWord:
			p.next()
			if cmd.HasRawArgs() || cmd.Remote != nil {
				return nil, p.unexpected(tok, fmt.Sprintf("unexpected %q after redirection", tok.raw))
			}
			if err := p.addWord(cmd, tok.word); err != nil {
				return nil, err
			}
			if cmd.Remote != nil {
				return cmd, nil
			}
		case tokHereDoc:
			p.next()
			p.lex.hereDocs = append(p.lex.hereDocs, hereDocTarget{doc: tok.hereDoc, command: cmd, redirect: len(cmd.Redirects)})
			cmd.Redirects = append(cmd.Redirects, Redirect{Kind: RedirHereDoc})
		case tokRedirect:
			p.next()
			redirect, err := p.parseRedirect(tok)
			if err != nil {
				return nil, err
			}
			cmd.Redirects = append(cmd.Redirects, redirect)
		default:
			if tok.kind == tokInvalid || (len(cmd.Args) == 0 && len(cmd.Env) == 0 && len(cmd.Redirects) == 0) {
				return nil, p.unexpected(tok, fmt.Sprintf("unexpected token %q", tok.raw))
			}
			return cmd, nil
		}
	}
}

func (p *parser) addWord(cmd *Command, word Word) error {
	if len(cmd.Args) == 0 {
		if assignment, ok := splitAssignment(word); ok {
			cmd.Env = append(cmd.Env, assignment)
			return nil
		}
		if strings.HasPrefix(word.Raw, "@") && len(word.Raw) > 1 {
			return p.addRemoteQuery(cmd, word)
		}
	}
	cmd.Args = append(cmd.Args, word)
	if len(cmd.Args) == 1 && word.Raw == "[[" {
		return p.readTestArgs(cmd)
	}
	if !cmd.HasRawArgs() {
		return nil
	}
	var err error
	cmd.RawArgs, err = p.lex.readRawArgs(rawArgCommands[word.Raw], p.inCondition)
	p.end = p.lex.pos
	return err
}

func (p *parser) readTestArgs(cmd *Command) error {
	for {
		switch tok := p.peekAs(braceInArgument); tok.kind {
		case tokInvalid:
			return tok.err
		case tokWord:
			p.next()
			cmd.Args = append(cmd.Args, tok.word)
			if tok.raw == "]]" {
				return nil
			}
		case tokRedirect, tokRParen:
			p.next()
			cmd.Args = append(cmd.Args, literalWordAt(tok.pos, tok.raw))
		case tokAndAnd, tokOrOr, tokLParen:
			p.next()
			cmd.Args = append(cmd.Args, literalWordAt(tok.pos, tok.raw))
			if err := p.continueAfter(tok); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

func (p *parser) addRemoteQuery(cmd *Command, word Word) error {
	if len(cmd.Env) > 0 || len(cmd.Redirects) > 0 {
		return &SyntaxError{Pos: word.Pos, Msg: fmt.Sprintf("%s must come first in its stage", word.Raw)}
	}
	cmd.Remote = &RemoteQuery{Node: word.Raw[1:]}
	if tok := p.peek(); tok.kind != tokWord && tok.kind != tokRedirect && tok.kind != tokHereDoc && tok.kind != tokInvalid {
		return nil
	}
	op, err := p.parseRemoteOp()
	cmd.Remote.Ops = []string{op}
	return err
}

func (p *parser) parseRemoteOp() (string, error) {
	start := p.peek().pos.Offset
	if _, err := p.parseCommand(); err != nil {
		return "", err
	}
	return strings.TrimSpace(p.lex.src[start:p.end]), nil
}

func (p *parser) parseRedirect(operator token) (Redirect, error) {
	redirect := Redirect{Kind: operator.redirect}
	if redirect.Kind == RedirErrToOut || redirect.Kind == RedirOutToErr {
		return redirect, nil
	}
	target := p.peek()
	if target.kind != tokWord {
		return redirect, p.unexpected(target, fmt.Sprintf("expected filename after %q", operator.raw))
	}
	p.next()
	redirect.Target = target.word
	return redirect, nil
}
