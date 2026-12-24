package repl

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const shortSHALength = 7

func readGitBranch(dir string) string {
	headPath := findGitHead(dir)
	if headPath == "" {
		return ""
	}
	head, err := os.ReadFile(headPath)
	if err != nil {
		return ""
	}
	return parseGitHead(string(head))
}

func findGitHead(dir string) string {
	if dir == "" {
		return ""
	}
	for dir = filepath.Clean(dir); ; dir = filepath.Dir(dir) {
		dotGit := filepath.Join(dir, ".git")
		if info, err := os.Stat(dotGit); err == nil {
			if info.IsDir() {
				return filepath.Join(dotGit, "HEAD")
			}
			return linkedGitHead(dir, dotGit)
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}

func linkedGitHead(dir, dotGit string) string {
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	link := strings.TrimSpace(string(data))
	if !strings.HasPrefix(link, "gitdir:") {
		return ""
	}
	gitDir := strings.TrimSpace(strings.TrimPrefix(link, "gitdir:"))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	return filepath.Join(gitDir, "HEAD")
}

func parseGitHead(content string) string {
	head := strings.TrimSpace(content)
	if strings.HasPrefix(head, "ref: ") {
		ref := strings.TrimSpace(strings.TrimPrefix(head, "ref: "))
		return strings.TrimPrefix(ref, "refs/heads/")
	}
	if len(head) > shortSHALength {
		return head[:shortSHALength]
	}
	return head
}

func ReadGitStatus(ctx context.Context, dir string) string {
	if ctx.Err() != nil || readGitBranch(dir) == "" {
		return ""
	}
	out, err := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", dir, "status", "--porcelain=v1", "-b", "--untracked-files=normal").Output()
	if err != nil {
		return ""
	}
	return parseGitStatus(string(out)).format()
}

type gitStatus struct {
	staged, dirty bool
	ahead, behind int
}

func parseGitStatus(out string) gitStatus {
	var status gitStatus
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "## ") {
			status.ahead, status.behind = parseGitTracking(line)
			continue
		}
		if len(line) < 2 {
			continue
		}
		index, worktree := line[0], line[1]
		if index == '?' {
			status.dirty = true
			continue
		}
		status.staged = status.staged || (index != ' ' && index != '!')
		status.dirty = status.dirty || (worktree != ' ' && worktree != '!')
	}
	return status
}

func parseGitTracking(header string) (ahead, behind int) {
	start := strings.IndexByte(header, '[')
	end := strings.LastIndexByte(header, ']')
	if start < 0 || end < start {
		return 0, 0
	}
	for _, part := range strings.Split(header[start+1:end], ",") {
		fields := strings.Fields(part)
		if len(fields) != 2 {
			continue
		}
		count, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		switch fields[0] {
		case "ahead":
			ahead = count
		case "behind":
			behind = count
		}
	}
	return ahead, behind
}

func (s gitStatus) format() string {
	var parts []string
	changes := ""
	if s.staged {
		changes += "+"
	}
	if s.dirty {
		changes += "*"
	}
	if changes != "" {
		parts = append(parts, ansiYellow+changes+ansiReset)
	}
	if s.ahead > 0 {
		parts = append(parts, fmt.Sprintf("%s↑%d%s", ansiGreen, s.ahead, ansiReset))
	}
	if s.behind > 0 {
		parts = append(parts, fmt.Sprintf("%s↓%d%s", ansiRed, s.behind, ansiReset))
	}
	return strings.Join(parts, " ")
}
