package engine

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const globCharacters = "*?["

func (s *Session) expandGlobPattern(pattern string) []string {
	if strings.Contains(pattern, "**") {
		return s.expandRecursiveGlob(pattern)
	}
	cwd := s.Cwd()
	isAbs := filepath.IsAbs(pattern)
	patSegs := strings.Split(filepath.ToSlash(filepath.Clean(pattern)), "/")
	globPattern := pattern
	if !isAbs {
		globPattern = filepath.Join(cwd, pattern)
	}
	matches, err := filepath.Glob(globPattern)
	if err != nil {
		return nil
	}
	sort.Strings(matches)
	filtered := matches[:0]
	for _, match := range matches {
		shown := match
		if !isAbs {
			if rel, err := filepath.Rel(cwd, match); err == nil {
				shown = rel
			}
		}
		shownSegs := strings.Split(filepath.ToSlash(filepath.Clean(shown)), "/")
		if hiddenByDotRule(patSegs, shownSegs) {
			continue
		}
		filtered = append(filtered, shown)
	}
	return filtered
}

func hiddenByDotRule(patSegs, matchSegs []string) bool {
	n := len(patSegs)
	if len(matchSegs) < n {
		n = len(matchSegs)
	}
	patStart := len(patSegs) - n
	matchStart := len(matchSegs) - n
	for i := 0; i < n; i++ {
		if strings.HasPrefix(matchSegs[matchStart+i], ".") && !strings.HasPrefix(patSegs[patStart+i], ".") {
			return true
		}
	}
	return false
}

func (s *Session) expandRecursiveGlob(pattern string) []string {
	segments := strings.Split(filepath.ToSlash(pattern), "/")
	fixed := 0
	for fixed < len(segments) && !strings.ContainsAny(segments[fixed], globCharacters) {
		fixed++
	}
	cwd := s.Cwd()
	isAbs := filepath.IsAbs(pattern)
	root := filepath.FromSlash(strings.Join(segments[:fixed], "/"))
	if !isAbs {
		root = filepath.Join(cwd, root)
	} else if root == "" {
		root = string(filepath.Separator)
	}

	var matches []string
	_ = filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		fromRoot, err := filepath.Rel(root, path)
		if err != nil || fromRoot == "." {
			return nil
		}
		if !matchGlobSegments(segments[fixed:], strings.Split(filepath.ToSlash(fromRoot), "/")) {
			return nil
		}
		if !isAbs {
			if rel, err := filepath.Rel(cwd, path); err == nil {
				path = rel
			}
		}
		matches = append(matches, path)
		return nil
	})
	sort.Strings(matches)
	return matches
}

func matchGlobSegments(pattern, path []string) bool {
	if len(pattern) == 0 {
		return len(path) == 0
	}
	if pattern[0] == "**" {
		if matchGlobSegments(pattern[1:], path) {
			return true
		}
		if len(path) > 0 && !strings.HasPrefix(path[0], ".") {
			return matchGlobSegments(pattern, path[1:])
		}
		return false
	}
	if len(path) == 0 {
		return false
	}
	if strings.HasPrefix(path[0], ".") && !strings.HasPrefix(pattern[0], ".") {
		return false
	}
	ok, err := filepath.Match(pattern[0], path[0])
	return err == nil && ok && matchGlobSegments(pattern[1:], path[1:])
}
