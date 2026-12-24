package engine

import (
	"bytes"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/corrupt952/tbdsh/internal/repl"
	"github.com/corrupt952/tbdsh/internal/table"
)

const maxSummaryRunes = 60

func candidateValues(cands []repl.Candidate) map[string]bool {
	values := make(map[string]bool, len(cands))
	for _, cand := range cands {
		values[cand.Value] = true
	}
	return values
}

func TestBuiltinRegistry_Names_AreUnique(t *testing.T) {
	owner := make(map[string]string)
	for _, spec := range builtins.specs {
		for _, name := range spec.names() {
			if name == "" || strings.ContainsAny(name, " \t") {
				t.Errorf("%s: %q is not a usable command name", spec.name, name)
			}
			if other, taken := owner[name]; taken {
				t.Errorf("%q is declared by both %s and %s", name, other, spec.name)
			}
			owner[name] = spec.name
		}
	}
}

func TestBuiltinRegistry_Declaration_IsComplete(t *testing.T) {
	known := make(map[builtinCategory]bool)
	for _, group := range builtinCategories {
		known[group.category] = true
	}
	for _, spec := range builtins.specs {
		if !known[spec.category] {
			t.Errorf("%s: category %d is not listed in builtinCategories", spec.name, spec.category)
		}
		if spec.summary == "" || strings.ContainsRune(spec.summary, '\n') || utf8.RuneCountInString(spec.summary) > maxSummaryRunes {
			t.Errorf("%s: summary %q must be one line of 1 to %d characters", spec.name, spec.summary, maxSummaryRunes)
		}
		if spec.readOnly == nil {
			t.Errorf("%s: no read-only rule", spec.name)
		}
		if spec.run == nil {
			t.Errorf("%s: no implementation", spec.name)
		}
		if spec.category == categoryOperator && spec.input == pipeNothing {
			t.Errorf("%s: an operator must accept piped input", spec.name)
		}
		if spec.arguments == columnArguments && spec.input == pipeNothing {
			t.Errorf("%s: takes column names but no piped table", spec.name)
		}
		for _, completion := range spec.completions {
			if completion[0] == "" || completion[1] == "" {
				t.Errorf("%s: completion %q needs a value and a hint", spec.name, completion)
			}
		}
	}
}

func TestBuiltinRegistry_Help_ListsEveryBuiltinWithSummary(t *testing.T) {
	var out bytes.Buffer
	NewSession(Options{}).builtinHelp(nil, &out)
	for _, spec := range builtins.specs {
		line := regexp.MustCompile(`(?m)^ +` + regexp.QuoteMeta(strings.Join(spec.names(), ", ")) + ` +` + regexp.QuoteMeta(spec.summary) + `$`)
		if !line.Match(out.Bytes()) {
			t.Errorf("help has no line for %s", spec.name)
		}
	}
}

func TestBuiltinRegistry_Completion_OffersEveryBuiltin(t *testing.T) {
	s := NewSession(Options{})
	afterPipe := candidateValues(s.Complete("ls | ", len("ls | ")))
	operators := candidateValues(nil)
	for _, name := range s.OperatorNames() {
		operators[name] = true
	}
	for _, spec := range builtins.specs {
		for _, name := range spec.names() {
			if name != "." && !candidateValues(s.Complete(name, len(name)))[name] {
				t.Errorf("%s is not offered as a command", name)
			}
			acceptsInput := spec.input != pipeNothing
			if afterPipe[name] != acceptsInput {
				t.Errorf("%s: offered after a pipe = %v, accepts input = %v", name, afterPipe[name], acceptsInput)
			}
			if operators[name] != acceptsInput {
				t.Errorf("%s: listed in OperatorNames = %v, accepts input = %v", name, operators[name], acceptsInput)
			}
		}
	}
}

func TestBuiltinRegistry_NameLists_AreSortedAndRecognized(t *testing.T) {
	s := NewSession(Options{})
	for label, names := range map[string][]string{"BuiltinNames": s.BuiltinNames(), "OperatorNames": s.OperatorNames()} {
		if len(names) == 0 || !sort.StringsAreSorted(names) {
			t.Errorf("%s is empty or unsorted: %q", label, names)
		}
		for _, name := range names {
			if !s.isBuiltin(name) {
				t.Errorf("%s lists %q, which is not a builtin", label, name)
			}
		}
	}
	if s.isBuiltin("no-such-builtin") || isRelOpName("no-such-builtin") {
		t.Error("an unknown name is reported as a builtin")
	}
}

func TestBuiltinRegistry_TableOnlyInput_IsConvertedFromPipedText(t *testing.T) {
	for _, spec := range builtins.specs {
		if spec.input == pipeTable && !isRelOpName(spec.name) {
			t.Errorf("%s accepts only tables, but piped text is not converted for it", spec.name)
		}
	}
}

func TestBuiltinRegistry_DeclaredColumns_MatchProducedTable(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "a.txt", "x\n")
	invocations := map[string]string{
		"du":           "du",
		"df":           "df",
		"ls":           "ls",
		"grep":         "grep x a.txt",
		"z":            "z -l",
		"results":      "results",
		"abbr":         "abbr add k v; abbr list",
		"env-apply":    `env-apply '{"K":"v"}'`,
		"env-rollback": `env-apply -q '{"K":"v"}'; env-rollback`,
	}
	produced := map[string]*table.Table{
		"ps":    buildPSTable(nil),
		"ports": buildPortsTable(nil, false, false),
	}
	for name, line := range invocations {
		run := runLine(dir, line)
		if run.err != nil || run.table == nil {
			t.Errorf("%s: err=%v stderr=%q", line, run.err, run.stderr)
			continue
		}
		produced[name] = run.table
	}
	for _, spec := range builtins.specs {
		if len(spec.columns) == 0 {
			continue
		}
		tbl, ok := produced[spec.name]
		if !ok {
			t.Errorf("%s declares columns but this test does not produce its table", spec.name)
			continue
		}
		if got := tableColumns(tbl); !reflect.DeepEqual(got, spec.columns) {
			t.Errorf("%s: declared columns %v, table has %v", spec.name, spec.columns, got)
		}
	}
}
