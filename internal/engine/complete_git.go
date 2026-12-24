package engine

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corrupt952/tbdsh/internal/repl"
)

const maxPackedRefsBytes = 4 << 20

func (s *Session) completeGit(args []string, word string) []repl.Candidate {
	set := newCandidateSet(word)
	switch {
	case len(args) == 0:
		for _, entry := range externalSubcommands["git"] {
			set.add(entry[0], entry[1])
		}
		branches, _ := readGitRefs(s.Cwd())
		for _, branch := range branches {
			set.add(branch, "branch")
		}
	case takesGitRef(args):
		branches, tags := readGitRefs(s.Cwd())
		for _, branch := range branches {
			set.add(branch, "branch")
		}
		for _, tag := range tags {
			set.add(tag, "tag")
		}
	}
	return set.cands
}

func takesGitRef(args []string) bool {
	switch args[0] {
	case "checkout", "switch", "merge", "rebase", "diff":
		return true
	case "branch":
		for _, arg := range args[1:] {
			if arg == "-d" || arg == "-D" {
				return true
			}
		}
	}
	return false
}

func readGitRefs(dir string) (branches, tags []string) {
	gitDir := findGitDir(dir)
	if gitDir == "" {
		return nil, nil
	}
	refsDir := sharedGitDir(gitDir)
	packed, _ := readFileCapped(filepath.Join(refsDir, "packed-refs"), maxPackedRefsBytes)
	return gitRefNames(refsDir, "heads", string(packed)), gitRefNames(refsDir, "tags", string(packed))
}

func sharedGitDir(gitDir string) string {
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return gitDir
	}
	common := strings.TrimSpace(string(data))
	if filepath.IsAbs(common) {
		return common
	}
	return filepath.Join(gitDir, common)
}

func findGitDir(dir string) string {
	if dir == "" {
		return ""
	}
	for cur := filepath.Clean(dir); ; cur = filepath.Dir(cur) {
		dotGit := filepath.Join(cur, ".git")
		if info, err := os.Stat(dotGit); err == nil {
			if info.IsDir() {
				return dotGit
			}
			return linkedGitDir(cur, dotGit)
		}
		if cur == filepath.Dir(cur) {
			return ""
		}
	}
}

func linkedGitDir(worktree, dotGit string) string {
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if filepath.IsAbs(target) {
		return target
	}
	return filepath.Join(worktree, target)
}

func gitRefNames(gitDir, kind, packedRefs string) []string {
	set := make(map[string]bool)
	root := filepath.Join(gitDir, "refs", kind)
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if name, err := filepath.Rel(root, path); err == nil {
			set[filepath.ToSlash(name)] = true
		}
		return nil
	})
	prefix := "refs/" + kind + "/"
	for _, line := range strings.Split(packedRefs, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && !strings.HasPrefix(line, "#") && strings.HasPrefix(fields[1], prefix) {
			set[strings.TrimPrefix(fields[1], prefix)] = true
		}
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
