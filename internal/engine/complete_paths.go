package engine

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/corrupt952/tbdsh/internal/repl"
)

func (s *Session) completePaths(word string, dirsOnly bool) []repl.Candidate {
	typedDir, base := splitTypedPath(word)
	dir := s.expandTilde(typedDir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(s.Cwd(), dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var cands []repl.Candidate
	for _, entry := range entries {
		name := entry.Name()
		isHidden := base == "" && strings.HasPrefix(name, ".")
		if isHidden || !strings.HasPrefix(name, base) || (dirsOnly && !entry.IsDir()) {
			continue
		}
		cand := repl.Candidate{Value: typedDir + name, Display: name, Hint: "file"}
		if entry.IsDir() {
			cand.Value += "/"
			cand.Hint = "dir"
		}
		cands = append(cands, cand)
	}
	return cands
}

func splitTypedPath(word string) (dir, base string) {
	if word == "~" {
		return "~/", ""
	}
	cut := strings.LastIndexAny(word, "/"+string(filepath.Separator)) + 1
	return word[:cut], word[cut:]
}
