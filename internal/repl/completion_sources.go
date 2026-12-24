package repl

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func completeCommandsAndPaths(line string, cursor int, builtins []string) []Candidate {
	left := line[:cursor]
	start := strings.LastIndexAny(left, " \t\r\n|;") + 1
	word := left[start:]
	if followsCommandStart(left[:start]) && !looksLikePath(word) {
		return completeCommands(word, builtins)
	}
	return completePaths(word)
}

func followsCommandStart(before string) bool {
	before = strings.TrimRight(before, " \t\r")
	if before == "" {
		return true
	}
	if strings.HasSuffix(before, ">&") {
		return false
	}
	for _, symbol := range []string{"\n", "|", ";", "&"} {
		if strings.HasSuffix(before, symbol) {
			return true
		}
	}
	return false
}

func looksLikePath(word string) bool {
	return strings.HasPrefix(word, ".") || strings.HasPrefix(word, "~") || strings.Contains(word, "/")
}

func completeCommands(prefix string, builtins []string) []Candidate {
	var out []Candidate
	seen := make(map[string]bool)
	add := func(name, hint string) {
		if strings.HasPrefix(name, prefix) && !seen[name] {
			seen[name] = true
			out = append(out, Candidate{Value: name, Display: name, Hint: hint})
		}
	}
	for _, name := range builtins {
		add(name, "builtin")
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), prefix) && isExecutable(entry) {
				add(entry.Name(), "cmd")
			}
		}
	}
	sortCandidates(out)
	return out
}

func isExecutable(entry os.DirEntry) bool {
	if entry.IsDir() {
		return false
	}
	info, err := entry.Info()
	if err != nil {
		return false
	}
	return info.Mode()&0o111 != 0 || filepath.Ext(entry.Name()) == ".exe"
}

func completePaths(word string) []Candidate {
	shownDir, base := "", word
	if word == "~" {
		shownDir, base = "~/", ""
	} else if slash := strings.LastIndexByte(word, '/'); slash >= 0 {
		shownDir, base = word[:slash+1], word[slash+1:]
	}
	readDir := "."
	if shownDir != "" {
		readDir = expandTilde(shownDir)
	}
	entries, err := os.ReadDir(readDir)
	if err != nil {
		return nil
	}

	var out []Candidate
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, base) || (base == "" && strings.HasPrefix(name, ".")) {
			continue
		}
		c := Candidate{Value: shownDir + name, Display: name, Hint: "file"}
		if entry.IsDir() {
			c.Value += "/"
			c.Hint = "dir"
		}
		out = append(out, c)
	}
	sortCandidates(out)
	return out
}

func sortCandidates(candidates []Candidate) {
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Value < candidates[j].Value
	})
}

func expandTilde(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[1:])
}
