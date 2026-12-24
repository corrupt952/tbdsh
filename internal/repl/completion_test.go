package repl

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func valuesOf(candidates []Candidate) string {
	values := ""
	for _, c := range candidates {
		values += c.Value + "(" + c.Hint + ") "
	}
	return values
}

func TestCompleteCommandsAndPaths_CommandPosition_ListsBuiltinsAndExecutables(t *testing.T) {
	bin := t.TempDir()
	tool := "tbdsh_tool"
	if runtime.GOOS == "windows" {
		tool += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, line := range []string{"tbdsh_", "ls | tbdsh_", "ls;tbdsh_", "ls && tbdsh_"} {
		got := valuesOf(completeCommandsAndPaths(line, len(line), []string{"tbdsh_builtin", "where"}))
		if want := "tbdsh_builtin(builtin) " + tool + "(cmd) "; got != want {
			t.Errorf("complete(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestCompleteCommandsAndPaths_ArgumentPosition_ListsFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeFile(t, filepath.Join(home, "data", "alpha", "x"), "")
	writeFile(t, filepath.Join(home, "data", "apple.txt"), "")
	writeFile(t, filepath.Join(home, "data", ".hidden"), "")
	dir := filepath.ToSlash(home) + "/data/"
	cases := map[string]string{
		"cat " + dir + "a": dir + "alpha/(dir) " + dir + "apple.txt(file) ",
		"cat " + dir:       dir + "alpha/(dir) " + dir + "apple.txt(file) ",
		"cat " + dir + ".": dir + ".hidden(file) ",
		"cat ~/d":          "~/data/(dir) ",
		"cat ~":            "~/data/(dir) ",
	}
	for line, want := range cases {
		if got := valuesOf(completeCommandsAndPaths(line, len(line), nil)); got != want {
			t.Errorf("complete(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestMenuRow_HintAndSelection(t *testing.T) {
	bytes := Candidate{Value: "disk_bytes", Hint: "i64 [bytes]"}
	branch := Candidate{Value: "refs/heads/main", Display: "main", Hint: "git branch"}
	if got, want := bytes.menuRow(10, 79, false), "  disk_bytes  "+ansiDim+"i64 [bytes]"+ansiReset; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
	if got, want := StripANSI(branch.menuRow(10, 79, false)), "  main        git branch"; got != want {
		t.Errorf("aligned row = %q, want %q", got, want)
	}
	if got, want := bytes.menuRow(10, 16, true), ansiReverse+"  disk_bytes  i6"+ansiReset; got != want {
		t.Errorf("selected row = %q, want %q", got, want)
	}
}

func TestComplete_SeveralCandidates_CyclesWithTabAndShiftTab(t *testing.T) {
	cfg := Config{Complete: func(string, int) []Candidate {
		return []Candidate{{Value: "one"}, {Value: "two"}, {Value: "three"}}
	}}
	for keys, want := range map[string]string{
		"\t":                        "x one",
		"\t\t":                      "x two",
		"\t\t\t\t":                  "x one",
		keysShiftTab:                "x three",
		"\t" + keysShiftTab:         "x three",
		"\t\t" + keysEsc:            "x o",
		"\t" + keysShiftTab + "\t!": "x one!",
	} {
		if got := typeLine(t, cfg, nil, "x o", keys, "\r"); got != want {
			t.Errorf("keys %q: line = %q, want %q", keys, got, want)
		}
	}
}

func TestComplete_MoreCandidatesThanRows_ScrollsMenu(t *testing.T) {
	cfg := Config{Complete: func(string, int) []Candidate {
		var out []Candidate
		for c := 'a'; c <= 'j'; c++ {
			out = append(out, Candidate{Value: string(c)})
		}
		return out
	}}
	ty := newTypist(t, 20, 20, cfg)
	ty.press("\t", func() { ty.screen.expect("top", 0, 3, "> a", "  a", "  b", "  c", "  d", "  e", "  f", "  g", "  h") })
	ty.press(keysShiftTab, func() {
		ty.screen.expect("bottom", 0, 3, "> j", "  c", "  d", "  e", "  f", "  g", "  h", "  i", "  j")
	})
	ty.press("\r", nil)
	ty.expectLine("j")
	ty.screen.expect("submitted", 1, 0, "> j")
}

func TestComplete_WideRunesInLine_PassesByteOffsetAndReplacesWord(t *testing.T) {
	cases := []struct {
		typed, left, want string
	}{
		{"echo 日本 /us", "echo 日本 /us", "echo 日本 /usr/"},
		{"echo 日本 /us tail" + strings.Repeat(keysLeft, 5), "echo 日本 /us", "echo 日本 /usr/ tail"},
		{"echo /us 日本" + strings.Repeat(keysLeft, 3), "echo /us", "echo /usr/ 日本"},
		{"echo 日本語 x" + strings.Repeat(keysLeft, 3), "echo 日本", "echo /usr/語 x"},
		{"日本" + keysAltEnter + "ls /us", "日本\nls /us", "日本\nls /usr/"},
	}
	for _, tc := range cases {
		var left string
		cfg := Config{Complete: func(line string, cursor int) []Candidate {
			left = line[:cursor]
			return []Candidate{{Value: "/usr/"}}
		}}
		if got := typeLine(t, cfg, nil, tc.typed, "\t", "\r"); got != tc.want || left != tc.left {
			t.Errorf("typed %q: text before cursor = %q, line = %q, want %q, %q", tc.typed, left, got, tc.left, tc.want)
		}
	}
}

func TestComplete_DefaultSourceAfterWideRunes_CompletesPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeFile(t, filepath.Join(home, "apple.txt"), "")
	if got := typeLine(t, Config{}, nil, "cat 日本 ~/ap", "\t", "\r"); got != "cat 日本 ~/apple.txt" {
		t.Fatalf("line = %q", got)
	}
}

func TestComplete_SingleCandidate_IsInsertedAndUndoable(t *testing.T) {
	cfg := Config{Complete: func(string, int) []Candidate { return []Candidate{{Value: "status"}} }}
	if got := typeLine(t, cfg, nil, "git st", "\t", "\r"); got != "git status" {
		t.Errorf("line = %q, want git status", got)
	}
	if got := typeLine(t, cfg, nil, "git st", "\t", keysUndo, "\r"); got != "git st" {
		t.Errorf("line after undo = %q, want git st", got)
	}
}
