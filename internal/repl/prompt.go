package repl

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const minShownDuration = 50 * time.Millisecond

func DefaultPrompt(cwd string, lastExit int) string {
	var b strings.Builder
	b.WriteString(ansiCyan + showControlsInline(abbreviateHome(cwd)) + ansiReset)
	if branch := readGitBranch(cwd); branch != "" {
		b.WriteString(" " + ansiMagenta + "(" + showControlsInline(branch) + ")" + ansiReset)
	}
	if lastExit != 0 {
		fmt.Fprintf(&b, " %s✗%d%s", ansiRed, lastExit, ansiReset)
	}
	b.WriteString(" " + ansiBrightWhite + "❯" + ansiReset + " ")
	return b.String()
}

func FormatRightPrompt(elapsed time.Duration, lastRows int, lastCols int) string {
	var parts []string
	if elapsed >= minShownDuration {
		parts = append(parts, formatDuration(elapsed))
	}
	if lastRows > 0 && lastCols > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", lastRows, lastCols))
	}
	if len(parts) == 0 {
		return ""
	}
	return ansiDim + strings.Join(parts, " ") + ansiReset
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return d.Round(time.Second).String()
}

func abbreviateHome(cwd string) string {
	clean := cleanDir(cwd)
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return clean
	}
	home = filepath.Clean(home)
	if clean == home || strings.HasPrefix(clean, home+string(filepath.Separator)) {
		return "~" + clean[len(home):]
	}
	return clean
}
