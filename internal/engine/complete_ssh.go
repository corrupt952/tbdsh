package engine

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/corrupt952/tbdsh/internal/repl"
)

const sshIncludeMaxDepth = 3

type sshHostEntry struct {
	alias    string
	hostName string
	user     string
}

func (e *sshHostEntry) hint() string {
	if e.user != "" && e.hostName != "" {
		return e.user + "@" + e.hostName
	}
	return e.hostName + e.user
}

type sshConfigReader struct {
	home    string
	budget  int
	visited map[string]bool
	entries []*sshHostEntry
	byAlias map[string]*sshHostEntry
}

func parseSSHConfigHosts(home, configPath string) []repl.Candidate {
	reader := sshConfigReader{
		home:    home,
		budget:  projectFileMaxBytes,
		visited: make(map[string]bool),
		byAlias: make(map[string]*sshHostEntry),
	}
	reader.read(configPath, 0)
	cands := make([]repl.Candidate, len(reader.entries))
	for i, entry := range reader.entries {
		cands[i] = candidate(entry.alias, shortHint(entry.hint(), maxProjectHintRunes))
	}
	return cands
}

func (r *sshConfigReader) read(path string, depth int) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if depth > sshIncludeMaxDepth || r.budget <= 0 || r.visited[path] {
		return
	}
	r.visited[path] = true
	data, ok := readFileCapped(path, r.budget)
	if !ok {
		return
	}
	r.budget -= len(data)

	var current []*sshHostEntry
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value := splitSSHDirective(line)
		if value == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "include":
			r.include(sshArguments(value), r.relativeIncludeBase(path, depth), depth)
		case "host":
			current = r.hosts(sshArguments(value))
		case "match":
			current = nil
		case "hostname":
			for _, entry := range current {
				if entry.hostName == "" {
					entry.hostName = value
				}
			}
		case "user":
			for _, entry := range current {
				if entry.user == "" {
					entry.user = value
				}
			}
		}
	}
}

func (r *sshConfigReader) include(patterns []string, baseDir string, depth int) {
	for _, pattern := range patterns {
		matches, err := filepath.Glob(r.expandIncludePath(pattern, baseDir))
		if err != nil {
			continue
		}
		for _, match := range matches {
			r.read(match, depth+1)
		}
	}
}

func (r *sshConfigReader) hosts(aliases []string) []*sshHostEntry {
	var current []*sshHostEntry
	for _, alias := range aliases {
		if strings.ContainsAny(alias, "*?!") {
			continue
		}
		entry, exists := r.byAlias[alias]
		if !exists {
			entry = &sshHostEntry{alias: alias}
			r.byAlias[alias] = entry
			r.entries = append(r.entries, entry)
		}
		current = append(current, entry)
	}
	return current
}

func sshArguments(value string) []string {
	var args []string
	for _, field := range strings.Fields(value) {
		if strings.HasPrefix(field, "#") {
			break
		}
		args = append(args, strings.Trim(field, `"'`))
	}
	return args
}

func (r *sshConfigReader) relativeIncludeBase(configPath string, depth int) string {
	if r.home != "" && depth == 0 {
		userDir := filepath.Join(r.home, ".ssh")
		if info, err := os.Stat(userDir); err == nil && info.IsDir() {
			return userDir
		}
	}
	return filepath.Dir(configPath)
}

func splitSSHDirective(line string) (key, value string) {
	end := strings.IndexAny(line, " \t=")
	if end <= 0 {
		return "", ""
	}
	value = strings.TrimSpace(line[end:])
	value = strings.TrimSpace(strings.TrimPrefix(value, "="))
	for _, quote := range []string{`"`, `'`} {
		if len(value) >= 2 && strings.HasPrefix(value, quote) && strings.HasSuffix(value, quote) {
			value = value[1 : len(value)-1]
			break
		}
	}
	return line[:end], value
}

func (r *sshConfigReader) expandIncludePath(pattern, baseDir string) string {
	if strings.HasPrefix(pattern, "~/") && r.home != "" {
		return filepath.Join(r.home, pattern[2:])
	}
	if filepath.IsAbs(pattern) {
		return pattern
	}
	return filepath.Join(baseDir, pattern)
}
