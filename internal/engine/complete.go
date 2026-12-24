package engine

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/repl"
)

type hintedValues [][2]string

func (h hintedValues) candidates() []repl.Candidate {
	cands := make([]repl.Candidate, len(h))
	for i, entry := range h {
		cands[i] = candidate(entry[0], entry[1])
	}
	return cands
}

func candidate(value, hint string) repl.Candidate {
	return repl.Candidate{Value: value, Display: value, Hint: hint}
}

func shortHint(text string, maxRunes int) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	return string([]rune(text)[:maxRunes-3]) + "..."
}

func matchCandidates(pool []repl.Candidate, prefix string) []repl.Candidate {
	var out []repl.Candidate
	for _, c := range pool {
		if strings.HasPrefix(c.Value, prefix) {
			out = append(out, c)
		}
	}
	return out
}

type candidateSet struct {
	prefix string
	seen   map[string]bool
	cands  []repl.Candidate
}

func newCandidateSet(prefix string) *candidateSet {
	return &candidateSet{prefix: prefix, seen: make(map[string]bool)}
}

func (c *candidateSet) add(value, hint string) {
	if strings.HasPrefix(value, c.prefix) && !c.seen[value] {
		c.seen[value] = true
		c.cands = append(c.cands, candidate(value, hint))
	}
}

func (c *candidateSet) sorted() []repl.Candidate {
	sort.Slice(c.cands, func(i, j int) bool { return c.cands[i].Value < c.cands[j].Value })
	return c.cands
}

type completionSpot struct {
	before  string
	word    string
	command string
	args    []string
}

func completionSpotAt(line string, cursor int) completionSpot {
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(line) {
		cursor = len(line)
	}
	prefix := line[:cursor]
	wordStart := strings.LastIndexAny(prefix, " \t|;&") + 1
	spot := completionSpot{before: strings.TrimSpace(prefix[:wordStart]), word: prefix[wordStart:]}
	stageStart := strings.LastIndexAny(spot.before, "|;&") + 1
	if fields := strings.Fields(spot.before[stageStart:]); len(fields) > 0 {
		spot.command, spot.args = fields[0], fields[1:]
	}
	return spot
}

func (c completionSpot) afterPipe() bool {
	return strings.HasSuffix(c.before, "|") && !strings.HasSuffix(c.before, "||")
}

func (c completionSpot) namesCommand() bool {
	if strings.ContainsAny(c.word, "/\\") || strings.HasPrefix(c.word, "~") || strings.HasPrefix(c.word, ".") {
		return false
	}
	return c.before == "" || strings.HasSuffix(c.before, "|") || strings.HasSuffix(c.before, ";") || strings.HasSuffix(c.before, "&&")
}

func (s *Session) Complete(line string, cursor int) []repl.Candidate {
	spot := completionSpotAt(line, cursor)
	switch {
	case strings.HasPrefix(spot.word, "$"):
		return s.completeVariables(spot.word)
	case spot.namesCommand() && spot.afterPipe():
		return matchCandidates(builtins.pipeCandidates(), spot.word)
	case spot.namesCommand():
		return s.completeCommandNames(spot.word)
	case spot.command == "":
		return s.completePaths(spot.word, false)
	default:
		return s.completeArgument(spot)
	}
}

func (s *Session) completeVariables(word string) []repl.Candidate {
	set := newCandidateSet(word)
	s.mu.Lock()
	for name := range s.env {
		set.add("$"+name, "env")
	}
	for name := range s.vars {
		set.add("$"+name, "var")
	}
	s.mu.Unlock()
	return set.sorted()
}

func (s *Session) completeCommandNames(word string) []repl.Candidate {
	set := newCandidateSet(word)
	for _, name := range s.BuiltinNames() {
		set.add(name, "builtin")
	}
	s.mu.Lock()
	for name := range s.funcs {
		set.add(name, "fn")
	}
	for name := range s.aliases {
		set.add(name, "alias")
	}
	pathEnv := s.env["PATH"]
	s.mu.Unlock()
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			set.add(entry.Name(), "cmd")
		}
	}
	return set.sorted()
}

func (s *Session) completeArgument(spot completionSpot) []repl.Candidate {
	if cands := s.completeCustom(spot.command, spot.word); len(cands) > 0 {
		return cands
	}
	if cands, handled := s.completeDynamic(spot.command, spot.args, spot.word); handled {
		return cands
	}
	isFlag := strings.HasPrefix(spot.word, "-")
	if !isFlag {
		if cands := s.completeDailyContext(spot.command, spot.args, spot.word); len(cands) > 0 {
			return cands
		}
	}
	if len(spot.args) == 0 {
		if cands := matchCandidates(firstArguments(spot.command).candidates(), spot.word); len(cands) > 0 {
			return cands
		}
	}
	if isFlag {
		spec, builtin := builtins.find(spot.command)
		if !builtin || spec.flags.style == rawArguments {
			if cands := s.completeFlags(spot.command, spot.word); len(cands) > 0 {
				return cands
			}
		}
		return s.completePaths(spot.word, false)
	}
	return s.completeOperand(spot)
}

func firstArguments(command string) hintedValues {
	if spec, ok := builtins.find(command); ok {
		return spec.completions
	}
	return externalSubcommands[command]
}

func (s *Session) completeOperand(spot completionSpot) []repl.Candidate {
	arguments := pathArguments
	if spec, ok := builtins.find(spot.command); ok {
		arguments = spec.arguments
	}
	if arguments == columnArguments {
		if cands := s.completeColumnsForLine(spot.before, spot.word); len(cands) > 0 {
			return cands
		}
	}
	return s.completePaths(spot.word, arguments == directoryArguments)
}
