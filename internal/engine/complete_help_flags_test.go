package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/repl"
)

type helpTool struct {
	session *Session
	name    string
	calls   string
}

func newHelpTool(t *testing.T, name, script string) helpTool {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script test on unix only")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	body := "#!/bin/sh\necho x >> '" + calls + "'\ncount=$(grep -c x '" + calls + "')\n" + script
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewSession(Options{})
	s.SetEnv("PATH", dir+string(filepath.ListSeparator)+s.GetEnv("PATH"))
	return helpTool{session: s, name: name, calls: calls}
}

func TestHelpFlagCompletion_SecondWord_ReusesTheFirstAnswerWithHints(t *testing.T) {
	tool := newHelpTool(t, "mytool", "echo 'Usage: mytool [options]'\n"+
		"echo '  -v, --verbose    enable verbose logging'\n"+
		"echo '  -p, --port       port number to listen on'\n"+
		"echo '  --pretty         pretty print output'\n")
	first := tool.session.Complete("mytool --p", len("mytool --p"))
	if len(first) != 2 || first[0].Value != "--port" || first[1].Value != "--pretty" || !strings.Contains(first[0].Hint, "port") {
		t.Fatalf("candidates = %+v", first)
	}
	second := tool.session.Complete("mytool -v", len("mytool -v"))
	if len(second) != 1 || second[0].Value != "-v" || tool.callCount(t) != 1 {
		t.Fatalf("candidates = %+v after %d calls", second, tool.callCount(t))
	}
}

func TestHelpFlagCompletion_PathNameOrReadOnly_DoesNotRunTheCommand(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	if err := os.WriteFile(filepath.Join(dir, "evil"), []byte("#!/bin/sh\necho hi > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewSession(Options{})
	s.SetEnv("PATH", dir+string(filepath.ListSeparator)+s.GetEnv("PATH"))
	s.mu.Lock()
	s.cwd = dir
	s.mu.Unlock()
	if got := s.completeFlags("./evil", "-"); len(got) != 0 {
		t.Errorf("./evil: %+v", got)
	}
	s.mu.Lock()
	s.readOnlyDepth = 1
	s.mu.Unlock()
	if got := s.completeFlags("evil", "-"); len(got) != 0 {
		t.Errorf("read-only: %+v", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the command was run during completion")
	}
}

func TestLimitBuffer_ConcurrentWrites_AreAccepted(t *testing.T) {
	buffer := &limitBuffer{limit: 1024}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				fmt.Fprintf(buffer, "line-%d-%d\n", id, j)
			}
		}(i)
	}
	wg.Wait()
	if buffer.Len() == 0 {
		t.Fatalf("nothing was kept")
	}
}

func TestHelpFlagHint_LongWideDescription_IsCutOnACharacterBoundary(t *testing.T) {
	cands := parseHelpFlags("  --utf8    " + strings.Repeat("あ", 80) + "\n")
	if len(cands) != 1 || !utf8.ValidString(cands[0].Hint) || !strings.HasSuffix(cands[0].Hint, "...") {
		t.Fatalf("candidates = %+v", cands)
	}
}

func (h helpTool) complete() []string {
	line := h.name + " --p"
	var values []string
	for _, cand := range h.session.Complete(line, len(line)) {
		values = append(values, cand.Value)
	}
	return values
}

func (h helpTool) callCount(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(h.calls)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "x")
}

func TestHelpFlagCompletion_ToolSlowerThanFirstLaunch_OffersFlags(t *testing.T) {
	tool := newHelpTool(t, "slowtool", "sleep 0.2\necho '  --pretty  pretty print'\n")
	if got := tool.complete(); len(got) != 1 || got[0] != "--pretty" {
		t.Fatalf("candidates = %q, want --pretty", got)
	}
}

func TestHelpFlagCompletion_InconclusiveAnswer_IsAskedAgain(t *testing.T) {
	for name, firstAnswer := range map[string]string{
		"stucktool":  "exec sleep 5",
		"failedtool": "exit 1",
	} {
		tool := newHelpTool(t, name, "[ \"$count\" -gt 1 ] || "+firstAnswer+"\necho '  --pretty  pretty print'\n")
		if got := tool.complete(); len(got) != 0 {
			t.Errorf("%s: first candidates = %q, want none", name, got)
		}
		if got := tool.complete(); len(got) != 1 || got[0] != "--pretty" {
			t.Errorf("%s: candidates after recovery = %q, want --pretty", name, got)
		}
	}
}

func TestFlagCache_Outcomes_DecideWhatIsRemembered(t *testing.T) {
	for _, tc := range []struct {
		name     string
		outcomes []helpOutcome
		want     bool
	}{
		{"answered", []helpOutcome{helpAnswered}, true},
		{"failed", []helpOutcome{helpFailed}, false},
		{"timed out once", []helpOutcome{helpTimedOut}, false},
		{"timed out twice", []helpOutcome{helpTimedOut, helpTimedOut}, true},
		{"timeouts split by a failure", []helpOutcome{helpTimedOut, helpFailed, helpTimedOut}, false},
	} {
		cache := flagCache{entries: make(map[string][]repl.Candidate), timeouts: make(map[string]int)}
		for _, outcome := range tc.outcomes {
			cache.record("/bin/tool", nil, outcome)
		}
		if _, remembered := cache.lookup("/bin/tool"); remembered != tc.want {
			t.Errorf("%s: remembered=%v, want %v", tc.name, remembered, tc.want)
		}
	}
}

func TestFlagCache_AnswerAfterTimeout_ResetsTheCount(t *testing.T) {
	cache := flagCache{entries: make(map[string][]repl.Candidate), timeouts: make(map[string]int)}
	cache.record("/bin/tool", nil, helpTimedOut)
	cache.record("/bin/tool", nil, helpAnswered)
	if count := cache.timeouts["/bin/tool"]; count != 0 {
		t.Errorf("timeouts after an answer = %d, want 0", count)
	}
}

func TestHelpFlagCompletion_TimedOutTwiceInARow_IsNotLaunchedAgain(t *testing.T) {
	tool := newHelpTool(t, "nevertool", "exec sleep 5\n")
	for i := 0; i < 4; i++ {
		if got := tool.complete(); len(got) != 0 {
			t.Errorf("candidates = %q, want none", got)
		}
	}
	if calls := tool.callCount(t); calls != 2 {
		t.Errorf("the tool was launched %d times, want 2", calls)
	}
}

func TestHelpFlagCompletion_TimeoutsNotInARow_AreForgotten(t *testing.T) {
	tool := newHelpTool(t, "flakytool",
		"case \"$count\" in 1|3) exec sleep 5 ;; 2) exit 1 ;; esac\necho '  --pretty  pretty print'\n")
	for i := 0; i < 3; i++ {
		if got := tool.complete(); len(got) != 0 {
			t.Errorf("attempt %d: candidates = %q, want none", i+1, got)
		}
	}
	if got := tool.complete(); len(got) != 1 || got[0] != "--pretty" {
		t.Errorf("fourth attempt: candidates = %q, want --pretty", got)
	}
}

func TestHelpFlagCompletion_ChildKeepsOutputOpen_StopsAtTheLimit(t *testing.T) {
	tool := newHelpTool(t, "wrappertool", "(sleep 10; echo x > \"$0.child-finished\") &\nwait\n")
	tool.complete()
	if _, err := os.Stat(filepath.Join(filepath.Dir(tool.calls), tool.name+".child-finished")); !os.IsNotExist(err) {
		t.Errorf("completion returned only after the child finished: %v", err)
	}
}

func TestHelpFlagCompletion_ConclusiveAnswer_IsCached(t *testing.T) {
	for name, answer := range map[string]string{
		"plaintool": "echo 'no flags here'",
		"usagetool": "echo '  --pretty  pretty print'\nexit 2",
	} {
		tool := newHelpTool(t, name, answer+"\n")
		first, second := tool.complete(), tool.complete()
		if len(first) != len(second) || tool.callCount(t) != 1 {
			t.Errorf("%s: candidates %q then %q after %d calls, want one call", name, first, second, tool.callCount(t))
		}
	}
}
