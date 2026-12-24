package engine

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/corrupt952/tbdsh/internal/repl"
)

type customCompletion struct {
	customCompletions map[string][]string
	dynamicCompProtos map[string]dynamicCompProto
}

func (s *Session) completeCustom(command, word string) []repl.Candidate {
	set := newCandidateSet(word)
	s.mu.Lock()
	for _, value := range s.customCompletions[command] {
		set.add(value, "custom")
	}
	s.mu.Unlock()
	return set.sorted()
}

type completeRequest struct {
	list   bool
	remove bool
	proto  dynamicCompProto
	words  []string
}

func parseCompleteArgs(args []string) (completeRequest, error) {
	var req completeRequest
	var err error
	flags := newFlagSet("complete")
	flags.stopAtOperand = true
	flags.toggle(&req.list, "-l")
	flags.toggle(&req.remove, "-r")
	flags.call(func() { req.proto = dynProtoCobra }, "--cobra")
	flags.call(func() { req.proto = dynProtoClap }, "--clap")
	if req.words, err = flags.parse(args); err != nil {
		return req, err
	}
	if len(args) == 0 {
		req.list = true
	}
	needed := 2
	if req.list {
		needed = 0
	} else if req.remove || req.proto != dynProtoNone {
		needed = 1
	}
	if len(req.words) < needed || (req.list && len(req.words) > 0) {
		return req, errors.New("complete: usage: complete <cmd> <cand1> [cand2 ...] | complete --cobra|--clap <cmd> | complete -l | complete -r <cmd>")
	}
	return req, nil
}

func completeReadOnlyRule(name string, args []string) string {
	if req, err := parseCompleteArgs(args); err != nil || req.list {
		return ""
	}
	return name
}

func (s *Session) builtinComplete(args []string, stdout, stderr io.Writer) int {
	req, err := parseCompleteArgs(args)
	if err != nil {
		return reportFailure(stderr, err)
	}
	if req.list {
		for _, line := range s.completionRules() {
			fmt.Fprintln(stdout, line)
		}
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	command := req.words[0]
	switch {
	case req.remove:
		for _, name := range req.words {
			delete(s.customCompletions, name)
			delete(s.dynamicCompProtos, name)
		}
	case req.proto != dynProtoNone:
		s.setDynamicProtocolLocked(req.proto, req.words)
	default:
		if s.customCompletions == nil {
			s.customCompletions = make(map[string][]string)
		}
		s.customCompletions[command] = append([]string(nil), req.words[1:]...)
	}
	return 0
}

func (s *Session) setDynamicProtocolLocked(proto dynamicCompProto, commands []string) {
	if s.dynamicCompProtos == nil {
		s.dynamicCompProtos = make(map[string]dynamicCompProto)
	}
	for _, command := range commands {
		s.dynamicCompProtos[command] = proto
	}
}

func (s *Session) completionRules() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	rules := make(map[string][]string)
	for command, values := range s.customCompletions {
		rules[command] = append(rules[command], command+": "+strings.Join(values, " "))
	}
	for command, proto := range s.dynamicCompProtos {
		rules[command] = append(rules[command], command+": ["+proto.String()+"]")
	}
	commands := make([]string, 0, len(rules))
	for command := range rules {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	var lines []string
	for _, command := range commands {
		lines = append(lines, rules[command]...)
	}
	return lines
}
