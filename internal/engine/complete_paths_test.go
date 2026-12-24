package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/corrupt952/tbdsh/internal/repl"
)

func orderedValues(cands []repl.Candidate) []string {
	values := make([]string, 0, len(cands))
	for _, c := range cands {
		values = append(values, c.Value)
	}
	return values
}

func completionSession(t *testing.T, dir string) *Session {
	t.Helper()
	var stdout, stderr bytes.Buffer
	return newLineSession(dir, &stdout, &stderr)
}

func completeAtEnd(s *Session, line string) []string {
	return orderedValues(s.Complete(line, len(line)))
}

func TestCompletePaths_TildeAlone_ListsHomeEntries(t *testing.T) {
	home := t.TempDir()
	writeFixture(t, home, "notes.txt", "")
	writeFixture(t, home, ".hidden", "")
	if err := os.Mkdir(filepath.Join(home, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := completionSession(t, t.TempDir())
	s.SetEnv("HOME", home)

	for _, line := range []string{"ls ~", "~", "ls ~/"} {
		want := []string{"~/notes.txt", "~/src/"}
		if got := completeAtEnd(s, line); !reflect.DeepEqual(got, want) {
			t.Errorf("Complete(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestCompletePaths_WideCharacterNames_KeepsTypedDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "資料"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(dir, "資料"), "一覧.csv", "a\n")
	s := completionSession(t, dir)

	for line, want := range map[string][]string{
		"open 資":     {"資料/"},
		"open 資料/一":  {"資料/一覧.csv"},
		"open ./資料/": {"./資料/一覧.csv"},
	} {
		if got := completeAtEnd(s, line); !reflect.DeepEqual(got, want) {
			t.Errorf("Complete(%q) = %q, want %q", line, got, want)
		}
	}
}
