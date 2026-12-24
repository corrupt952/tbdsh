package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"

	rnet "github.com/corrupt952/tbdsh/internal/net"
)

var optInBuiltins = []builtinSpec{
	{
		name:     "secret",
		category: categoryOptIn,
		summary:  "keep values out of the environment and output",
		flags:    parsesFlags,
		readOnly: readOnlyAllowed,
		completions: hintedValues{
			{"set", "store redacted secret"},
			{"list", "list secret names"},
			{"unset", "remove secret"},
		},
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinSecret(call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "sandbox",
		category: categoryOptIn,
		summary:  "run a block in a read-only scope: sandbox --ro { ... }",
		flags:    takesRawArguments,
		readOnly: readOnlyAllowed,
		completions: hintedValues{
			{"--ro", "read-only scope"},
		},
		run: func(context.Context, *Session, builtinCall) builtinResult {
			return failed(errors.New("sandbox: expected --ro { ... }"))
		},
	},
	{
		name:     "nodes",
		category: categoryOptIn,
		summary:  "manage remote nodes",
		flags:    parsesFlags,
		readOnly: readOnlyAllowed,
		completions: hintedValues{
			{"add", "register remote worker"},
			{"list", "list registered nodes"},
			{"remove", "remove registered node"},
			{"rm", "remove registered node"},
		},
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinNodes(call.args, call.stdout, call.stderr))
		},
	},
}

func (s *Session) builtinSecret(args []string, stdout, stderr io.Writer) int {
	action, operands, err := splitSubcommand("secret", args)
	if err != nil {
		return reportFailure(stderr, err)
	}
	switch action {
	case "":
		err = errors.New("secret: usage: secret set <name> <val> | secret list | secret unset <name>")
	case "set":
		err = s.setSecret(operands)
	case "list":
		if len(operands) > 0 {
			err = tooManyArguments("secret list")
			break
		}
		for _, name := range s.secretNames() {
			fmt.Fprintf(stdout, "%s=<redacted>\n", name)
		}
	case "unset":
		err = s.unsetSecret(operands)
	default:
		err = fmt.Errorf("secret: unknown subcommand %q", action)
	}
	return reportFailure(stderr, err)
}

func (s *Session) setSecret(operands []string) error {
	if len(operands) < 2 {
		return errors.New("secret: usage: secret set <name> <val>")
	}
	if len(operands) > 2 {
		return tooManyArguments("secret set")
	}
	if err := validateEnvKey("secret", operands[0]); err != nil {
		return err
	}
	s.storeSecret(operands[0], operands[1])
	return nil
}

func (s *Session) unsetSecret(operands []string) error {
	if len(operands) < 1 {
		return errors.New("secret: usage: secret unset <name>")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownSecrets()
	for _, name := range operands {
		delete(s.secrets, name)
	}
	return nil
}

func (s *Session) storeSecret(name, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownSecrets()
	s.ownEnv()
	s.ownVars()
	s.secrets[name] = value
	delete(s.env, name)
	delete(s.vars, name)
	for i := range s.envTxStack {
		var kept []envPrevEntry
		for _, entry := range s.envTxStack[i].entries {
			if entry.key != name {
				kept = append(kept, entry)
			}
		}
		s.envTxStack[i].entries = kept
	}
}

func (s *Session) secretNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.secrets))
	for name := range s.secrets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (s *Session) builtinNodes(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "add" {
		return reportFailure(stderr, s.addNode(args[1:]))
	}
	action, operands, err := splitSubcommand("nodes", args)
	if err != nil {
		return reportFailure(stderr, err)
	}
	switch action {
	case "", "list":
		if len(operands) > 0 {
			err = tooManyArguments("nodes list")
			break
		}
		s.listNodes(stdout)
	case "remove", "rm":
		err = s.removeNode(operands)
	default:
		err = fmt.Errorf("nodes: unknown subcommand %q", action)
	}
	return reportFailure(stderr, err)
}

func (s *Session) removeNode(operands []string) error {
	if len(operands) < 1 {
		return errors.New("nodes: usage: nodes remove <name>")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownNodes()
	for _, name := range operands {
		delete(s.nodes, name)
	}
	return nil
}

func (s *Session) listNodes(stdout io.Writer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.nodes))
	for name := range s.nodes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(stdout, "%s\t%s\n", s.nodes[name].name, s.nodes[name].addr)
	}
}

func (s *Session) addNode(args []string) error {
	var tlsCfg rnet.TLSConfig
	lease := ""
	flags := newFlagSet("nodes add")
	flags.text(&tlsCfg.CACertPath, "--ca")
	flags.text(&tlsCfg.CertPath, "--cert")
	flags.text(&tlsCfg.KeyPath, "--key")
	flags.text(&lease, "--lease")
	operands, err := flags.parse(args)
	if err != nil {
		return err
	}
	if len(operands) != 2 {
		return errors.New("nodes: usage: nodes add <name> <addr> [--ca ... --cert ... --key ... --lease ...]")
	}
	s.RegisterNode(operands[0], operands[1], tlsCfg, lease)
	return nil
}
