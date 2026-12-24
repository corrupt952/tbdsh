package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/corrupt952/tbdsh/internal/repl"
)

const (
	projectFileMaxBytes = 256 * 1024
	maxProjectHintRunes = 50
	procfsRoot          = "/proc"
)

var (
	makeTargetRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_./-]*$`)
	justRecipeRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
	assignmentRe = regexp.MustCompile(`^[^:]*:{1,3}=`)
)

func (s *Session) completeDailyContext(command string, args []string, word string) []repl.Candidate {
	if command == "git" {
		return s.completeGit(args, word)
	}
	return matchCandidates(s.toolCandidates(filepath.Base(command), args, word), word)
}

func (s *Session) toolCandidates(tool string, args []string, word string) []repl.Candidate {
	afterRun := len(args) == 1 && args[0] == "run"
	switch tool {
	case "scp", "sftp", "rsync":
		if strings.Contains(word, ":") {
			return nil
		}
		return s.sshHosts()
	case "ssh":
		return s.sshHosts()
	case "make":
		return parseMakefileTargets(s.Cwd())
	case "just":
		return parseJustfileRecipes(s.Cwd())
	case "npm", "pnpm", "bun":
		if afterRun {
			return parsePackageJSONScripts(s.Cwd())
		}
	case "yarn":
		if afterRun || len(args) == 0 {
			return parsePackageJSONScripts(s.Cwd())
		}
	case "kill":
		return scanRunningPIDs()
	}
	return nil
}

func (s *Session) sshHosts() []repl.Candidate {
	home := s.homeDir()
	if home == "" {
		return nil
	}
	return parseSSHConfigHosts(home, filepath.Join(home, ".ssh", "config"))
}

func readFirstFile(dir string, names ...string) []string {
	for _, name := range names {
		if data, ok := readFileCapped(filepath.Join(dir, name), projectFileMaxBytes); ok {
			return strings.Split(string(data), "\n")
		}
	}
	return nil
}

func parseMakefileTargets(dir string) []repl.Candidate {
	set := newCandidateSet("")
	for _, line := range readFirstFile(dir, "Makefile", "makefile", "GNUmakefile") {
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "#") {
			continue
		}
		targets, _, isRule := strings.Cut(line, ":")
		if !isRule || assignmentRe.MatchString(line) {
			continue
		}
		for _, target := range strings.Fields(targets) {
			if makeTargetRe.MatchString(target) {
				set.add(target, "make target")
			}
		}
	}
	return set.cands
}

func parseJustfileRecipes(dir string) []repl.Candidate {
	set := newCandidateSet("")
	for _, line := range readFirstFile(dir, "justfile", "Justfile", ".justfile") {
		head, _, isRecipe := strings.Cut(strings.TrimLeft(line, "@"), ":")
		if !isRecipe || assignmentRe.MatchString(line) {
			continue
		}
		name := head
		if end := strings.IndexAny(head, " \t("); end >= 0 {
			name = head[:end]
		}
		switch name {
		case "alias", "export", "set", "import", "mod":
			continue
		}
		if justRecipeRe.MatchString(name) {
			set.add(name, "just recipe")
		}
	}
	return set.cands
}

func parsePackageJSONScripts(dir string) []repl.Candidate {
	data, ok := readFileCapped(filepath.Join(dir, "package.json"), projectFileMaxBytes)
	if !ok {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil
	}
	cands := make([]repl.Candidate, 0, len(pkg.Scripts))
	for name, script := range pkg.Scripts {
		cands = append(cands, candidate(name, shortHint(script, maxProjectHintRunes)))
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].Value < cands[j].Value })
	return cands
}

func scanRunningPIDs() []repl.Candidate {
	entries, err := os.ReadDir(procfsRoot)
	if err != nil {
		return nil
	}
	var cands []repl.Candidate
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		name, err := os.ReadFile(filepath.Join(procfsRoot, entry.Name(), "comm"))
		if err != nil {
			continue
		}
		cands = append(cands, candidate(entry.Name(), shortHint(string(name), maxProjectHintRunes)))
	}
	return cands
}
