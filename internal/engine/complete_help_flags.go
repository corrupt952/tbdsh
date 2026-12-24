package engine

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/corrupt952/tbdsh/internal/repl"
)

const (
	maxHelpFlagCacheEntries = 128
	helpFlagMaxBytes        = 64 * 1024
	maxHelpHintRunes        = 60
	maxHelpTimeoutsInARow   = 2
	helpFlagTimeout         = time.Second
)

var (
	helpFlagTokenRe = regexp.MustCompile(`(^|[\s,(\[])(--[a-zA-Z0-9][a-zA-Z0-9_-]*|-[a-zA-Z0-9])\b`)
	helpFlagDescRe  = regexp.MustCompile(`\s{2,}|\t+`)
)

type helpOutcome uint8

const (
	helpAnswered helpOutcome = iota
	helpFailed
	helpTimedOut
)

type flagCache struct {
	mu       sync.Mutex
	entries  map[string][]repl.Candidate
	order    []string
	timeouts map[string]int
}

var helpFlagCache = flagCache{
	entries:  make(map[string][]repl.Candidate),
	timeouts: make(map[string]int),
}

func (c *flagCache) lookup(binPath string) ([]repl.Candidate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	flags, ok := c.entries[binPath]
	return flags, ok
}

func (c *flagCache) record(binPath string, flags []repl.Candidate, outcome helpOutcome) {
	c.mu.Lock()
	defer c.mu.Unlock()
	timeouts := c.timeouts[binPath] + 1
	delete(c.timeouts, binPath)
	switch {
	case outcome == helpAnswered, outcome == helpTimedOut && timeouts >= maxHelpTimeoutsInARow:
		c.storeLocked(binPath, flags)
	case outcome == helpTimedOut:
		c.timeouts[binPath] = timeouts
	}
}

func (c *flagCache) storeLocked(binPath string, flags []repl.Candidate) {
	if _, exists := c.entries[binPath]; !exists {
		if len(c.order) >= maxHelpFlagCacheEntries {
			delete(c.entries, c.order[0])
			c.order = c.order[1:]
		}
		c.order = append(c.order, binPath)
	}
	c.entries[binPath] = flags
}

func namesPath(command string) bool {
	return strings.ContainsRune(command, '/') || strings.ContainsRune(command, filepath.Separator)
}

func (s *Session) completeFlags(command, word string) []repl.Candidate {
	if namesPath(command) || s.isReadOnly() {
		return nil
	}
	binPath, err := s.lookPath(command)
	if err != nil {
		return nil
	}
	if abs, err := filepath.Abs(binPath); err == nil {
		binPath = abs
	}
	flags, cached := helpFlagCache.lookup(binPath)
	if !cached {
		var outcome helpOutcome
		flags, outcome = fetchHelpFlags(binPath, s.getEnv("PATH"))
		helpFlagCache.record(binPath, flags, outcome)
	}
	return matchCandidates(flags, word)
}

func fetchHelpFlags(binPath, pathEnv string) ([]repl.Candidate, helpOutcome) {
	ctx, cancel := context.WithTimeout(context.Background(), helpFlagTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "--help")
	cmd.Env = []string{"PATH=" + pathEnv, "LANG=C", "LC_ALL=C", "TERM=dumb"}
	help, err := outputUntilDone(ctx, cmd, stdoutAndStderr, helpFlagMaxBytes)
	flags := parseHelpFlags(help)
	switch {
	case ctx.Err() != nil:
		return flags, helpTimedOut
	case err != nil && len(flags) == 0:
		return nil, helpFailed
	default:
		return flags, helpAnswered
	}
}

func parseHelpFlags(help string) []repl.Candidate {
	hints := make(map[string]string)
	for _, line := range strings.Split(help, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "-") {
			continue
		}
		names, hint := line, ""
		if gap := helpFlagDescRe.FindStringIndex(line); gap != nil {
			names, hint = line[:gap[0]], shortHint(line[gap[1]:], maxHelpHintRunes)
		}
		for _, match := range helpFlagTokenRe.FindAllStringSubmatch(names, -1) {
			if hints[match[2]] == "" {
				hints[match[2]] = hint
			}
		}
	}
	cands := make([]repl.Candidate, 0, len(hints))
	for flag, hint := range hints {
		cands = append(cands, candidate(flag, hint))
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].Value < cands[j].Value })
	return cands
}
