package syntax

import (
	"reflect"
	"strings"
	"testing"
)

func mustParse(t *testing.T, src string) []Stmt {
	t.Helper()
	prog, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", src, err)
	}
	return prog.Stmts
}

func mustParsePipeline(t *testing.T, src string) *Pipeline {
	t.Helper()
	stmts := mustParse(t, src)
	if len(stmts) != 1 {
		t.Fatalf("Parse(%q): got %d statements, want 1", src, len(stmts))
	}
	stmt, ok := stmts[0].(*PipelineStmt)
	if !ok {
		t.Fatalf("Parse(%q): got %T, want *PipelineStmt", src, stmts[0])
	}
	return stmt.Pipeline
}

func mustParseCommand(t *testing.T, src string) *Command {
	t.Helper()
	pl := mustParsePipeline(t, src)
	if len(pl.Commands) != 1 {
		t.Fatalf("Parse(%q): got %d commands, want 1", src, len(pl.Commands))
	}
	return pl.Commands[0]
}

func rawWords(words []Word) []string {
	var out []string
	for _, w := range words {
		out = append(out, w.Raw)
	}
	return out
}

func assertPositionedError(t *testing.T, src string, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("Parse(%q): expected an error", src)
		return
	}
	if !strings.Contains(err.Error(), "line ") || !strings.Contains(err.Error(), "col ") {
		t.Errorf("Parse(%q): error has no line and column: %v", src, err)
	}
}

func TestParse_PipelinesAndLists_NestLeftToRight(t *testing.T) {
	stmts := mustParse(t, "ls -la |\n\twhere size > 100MiB |\n\tsort size && echo ok || echo fail &")
	top, ok := stmts[0].(*ListStmt)
	if len(stmts) != 1 || !ok || top.Op != "||" {
		t.Fatalf("got %d statements, top %#v", len(stmts), stmts[0])
	}
	left, ok := top.Left.(*ListStmt)
	if !ok || left.Op != "&&" {
		t.Fatalf("got left %#v", top.Left)
	}
	if n := len(left.Left.(*PipelineStmt).Pipeline.Commands); n != 3 {
		t.Fatalf("got %d stages, want 3", n)
	}
	if !top.Right.(*PipelineStmt).Pipeline.Background {
		t.Fatalf("trailing & must mark the last pipeline as background")
	}
}

func TestParse_Redirections_KeepOrder(t *testing.T) {
	cases := []struct {
		src  string
		want []RedirectKind
	}{
		{
			`cmd < in.txt > out.txt 2>&1 >> app.txt 2> err.txt 2>> err2.txt &> all.txt`,
			[]RedirectKind{RedirIn, RedirOut, RedirErrToOut, RedirAppend, RedirErrOut, RedirErrAppend, RedirAllOut},
		},
		{`cmd >&2 1>&2 &>> all.log`, []RedirectKind{RedirOutToErr, RedirOutToErr, RedirAllAppend}},
		{`echo hi 1> out.txt 1>> app.txt 1>&2`, []RedirectKind{RedirOut, RedirAppend, RedirOutToErr}},
		{`cat <<< "hello $USER"`, []RedirectKind{RedirHereString}},
	}
	for _, tc := range cases {
		var got []RedirectKind
		for _, r := range mustParseCommand(t, tc.src).Redirects {
			got = append(got, r.Kind)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.src, got, tc.want)
		}
	}
	redirects := mustParseCommand(t, `echo hi 1> out.txt 1>> app.txt`).Redirects
	if redirects[0].Target.Raw != "out.txt" || redirects[1].Target.Raw != "app.txt" {
		t.Errorf("unexpected targets: %#v", redirects)
	}
}

func TestParse_Words_SplitIntoParts(t *testing.T) {
	cmd := mustParseCommand(t, `FOO=bar echo 'literal $X' "hi $USER ${HOME} $? $! $$ $1 $@ $# $(date +%s)" ~/docs *.go ""`)
	if len(cmd.Env) != 1 || cmd.Env[0].Key != "FOO" || cmd.Env[0].Value.Raw != "bar" {
		t.Fatalf("unexpected inline env: %#v", cmd.Env)
	}
	if len(cmd.Args) != 6 {
		t.Fatalf("got %d args, want 6", len(cmd.Args))
	}
	single := []WordPart{{Kind: PartLiteral, Text: "literal $X", Quoted: true}}
	if !reflect.DeepEqual(cmd.Args[1].Parts, single) {
		t.Fatalf("unexpected single-quoted word: %#v", cmd.Args[1])
	}
	var vars []string
	var substitution string
	for _, p := range cmd.Args[2].Parts {
		if p.Kind == PartVar {
			vars = append(vars, p.Text)
		}
		if p.Kind == PartCmdSub {
			substitution = p.Text
		}
	}
	if got := strings.Join(vars, ","); got != "USER,HOME,?,!,$,1,@,#" {
		t.Fatalf("got variables %q", got)
	}
	if substitution != "date +%s" {
		t.Fatalf("got substitution %q", substitution)
	}
	if !cmd.Args[3].HasTilde {
		t.Fatalf("expected a tilde word")
	}
	empty := []WordPart{{Kind: PartLiteral, Quoted: true}}
	if !reflect.DeepEqual(cmd.Args[5].Parts, empty) {
		t.Fatalf("an empty quoted word must keep one quoted part, got %#v", cmd.Args[5].Parts)
	}
}

func TestParse_ControlFlowAndDeclarations_ProduceStatements(t *testing.T) {
	stmts := mustParse(t, `
if x >= 10 and name contains "foo" {
	echo big
} else {
	echo small
}
for f in a b c {
	echo $f
}
fn greet(name, msg) {
	echo $name $msg
}
def helper(x) {
	echo $x
}
try {
	failcmd
} catch err {
	echo $err
}
let data = ls | sort name
export A=1 B=two
alias ll='ls -la'
abbr gs='git status'
sandbox --ro { ls }
export FOO
`)
	if len(stmts) != 11 {
		t.Fatalf("got %d statements, want 11", len(stmts))
	}
	if s, ok := stmts[0].(*IfStmt); !ok || s.Cond.Expr == nil || len(s.ElseBody) != 1 {
		t.Errorf("unexpected if: %#v", stmts[0])
	}
	if s, ok := stmts[1].(*ForStmt); !ok || s.Var != "f" || len(s.Items) != 3 {
		t.Errorf("unexpected for: %#v", stmts[1])
	}
	if s, ok := stmts[2].(*FnStmt); !ok || s.Name != "greet" || !reflect.DeepEqual(s.Params, []string{"name", "msg"}) {
		t.Errorf("unexpected fn: %#v", stmts[2])
	}
	if s, ok := stmts[3].(*FnStmt); !ok || s.Name != "helper" || len(s.Params) != 1 {
		t.Errorf("unexpected def: %#v", stmts[3])
	}
	if s, ok := stmts[4].(*TryStmt); !ok || s.CatchVar != "err" {
		t.Errorf("unexpected try: %#v", stmts[4])
	}
	if s, ok := stmts[5].(*LetStmt); !ok || s.Name != "data" || len(s.Pipeline.Commands) != 2 {
		t.Errorf("unexpected let: %#v", stmts[5])
	}
	if s, ok := stmts[6].(*ExportStmt); !ok || !s.HasValue || len(s.Assignments) != 2 || s.Assignments[1].Key != "B" {
		t.Errorf("unexpected export: %#v", stmts[6])
	}
	if s, ok := stmts[7].(*AliasStmt); !ok || s.Kind != "alias" || s.Name != "ll" {
		t.Errorf("unexpected alias: %#v", stmts[7])
	}
	if s, ok := stmts[8].(*AliasStmt); !ok || s.Kind != "abbr" || s.Name != "gs" {
		t.Errorf("unexpected abbr: %#v", stmts[8])
	}
	if s, ok := stmts[9].(*SandboxStmt); !ok || !s.ReadOnly || len(s.Body) != 1 {
		t.Errorf("unexpected sandbox: %#v", stmts[9])
	}
	if s, ok := stmts[10].(*ExportStmt); !ok || s.HasValue || len(s.Assignments) != 1 {
		t.Errorf("unexpected bare export: %#v", stmts[10])
	}
}

func TestParse_AbbrWithoutSingleAssignment_StaysCommand(t *testing.T) {
	for _, src := range []string{`abbr add g echo`, `abbr remove g`, `abbr list`, `abbr`, `abbr a=b c`, `sandbox`, `sandbox --ro`} {
		mustParseCommand(t, src)
	}
}

func TestParse_LetWithoutSpaces_NamesVariable(t *testing.T) {
	for _, src := range []string{`let t=open a.csv | take 1`, `let t = open a.csv | take 1`} {
		stmt, ok := mustParse(t, src)[0].(*LetStmt)
		if !ok || stmt.Name != "t" || len(stmt.Pipeline.Commands) != 2 {
			t.Errorf("%q: got %#v", src, stmt)
		}
	}
}

func TestParse_MalformedSource_ReportsPosition(t *testing.T) {
	for _, src := range []string{
		`echo "unterminated`, `echo 'unterminated`, `if true { echo hi`, `try { echo a }`, `echo >`,
		"cat <<EOF\nno closing delim\n", `cat <(echo hi`, `tee >(cat`, `echo ${VAR:-unterminated`, `echo ${}`,
		`echo $((1 + 2`, `echo $((1 + 2)`, `echo $'unterminated`, `echo $'escaped\'`, `echo $'trail\`,
		`export 123bad`, `foo ) bar`, `let x = sleep 1 &`, `where v > 1 2>err.txt extra`, `sandbox --ro { ls } | cat`,
	} {
		_, err := Parse(src)
		assertPositionedError(t, src, err)
	}
}

func TestParse_ErrorAfterCompleteStatements_ReturnsPrecedingStatements(t *testing.T) {
	prog, err := Parse("echo a\necho b; rm \"x\nnever")
	if err == nil {
		t.Fatal("expected an error")
	}
	if len(prog.Stmts) != 2 {
		t.Fatalf("got %d statements, want 2", len(prog.Stmts))
	}
}

func TestParse_HereDocs_AttachBodies(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"unquoted", "cat <<EOF\nhello $USER\nline 2\nEOF\n", []string{"hello USER\nline 2\n"}},
		{"single quoted", "cat <<'EOF'\n$VAR\nEOF\n", []string{"$VAR\n"}},
		{"double quoted", "cat <<\"EOF\"\n$VAR\nEOF\n", []string{"$VAR\n"}},
		{"tab strip", "cat <<-EOF\n\t\thello\n\tworld\n\tEOF\n", []string{"hello\nworld\n"}},
		{"two on one line", "cmd <<A <<B\none\nA\ntwo\nB\n", []string{"one\n", "two\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, r := range mustParseCommand(t, tc.src).Redirects {
				if r.Kind != RedirHereDoc {
					t.Fatalf("got kind %v", r.Kind)
				}
				got = append(got, partTexts(r.Target))
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	pl := mustParsePipeline(t, "cat <<EOF | wc -l\na\nb\nEOF\n")
	if len(pl.Commands) != 2 || pl.Commands[0].Redirects[0].Target.Raw != "a\nb\n" {
		t.Fatalf("heredoc body must belong to the first stage: %#v", pl.Commands[0])
	}
}

func partTexts(w Word) string {
	var text strings.Builder
	for _, part := range w.Parts {
		text.WriteString(part.Text)
	}
	return text.String()
}

func TestParse_Words_PointAtTheirSource(t *testing.T) {
	for _, src := range []string{
		"  echo a \"b c\" {d,e} f{}",
		"A=1 B=\"x y\" cmd $(id) > out 2> err",
		"cat <<EOF <<-'END'\none $x\nEOF\n\t\ttwo\n\tEND\n",
		"cat <<< 'a b'",
		"watch -n 1s { ps | take 1 } x",
		"[[ -n a && ( b < c || d ) ]] > out",
		"echo a \\\n  b",
	} {
		cmd := mustParseCommand(t, src)
		words := append([]Word{}, cmd.Args...)
		for _, a := range cmd.Env {
			words = append(words, a.Value)
		}
		for _, r := range cmd.Redirects {
			words = append(words, r.Target)
		}
		for _, w := range words {
			if !strings.HasPrefix(src[w.Pos.Offset:], w.Raw) || w.Raw == "" {
				t.Errorf("%q: word %q does not match the source at %+v", src, w.Raw, w.Pos)
			}
		}
	}
}

func TestParse_HereDocBody_ExpandsOnlyWithoutQuotedDelimiter(t *testing.T) {
	body := mustParseCommand(t, "cat <<EOF\n\\$A $(id) \"q\" \\n\nEOF\n").Redirects[0].Target
	want := []WordPart{
		{Kind: PartLiteral, Text: "$A ", Quoted: true},
		{Kind: PartCmdSub, Text: "id", Quoted: true},
		{Kind: PartLiteral, Text: " \"q\" \\n\n", Quoted: true},
	}
	if !reflect.DeepEqual(body.Parts, want) {
		t.Errorf("got %#v", body.Parts)
	}
	literal := mustParseCommand(t, "cat <<'EOF'\n$A $(id)\nEOF\n").Redirects[0].Target
	if len(literal.Parts) != 1 || literal.Parts[0].Kind != PartLiteral {
		t.Errorf("got %#v", literal.Parts)
	}
}

func TestParse_NestedSource_SkipsQuotesCommentsAndHereDocs(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`echo $(printf "a)b" ')' c)`, `printf "a)b" ')' c`},
		{"echo $(echo a # it's )\necho b)", "echo a # it's )\necho b"},
		{"echo $(cat <<EOF\n) '\nEOF\n)", "cat <<EOF\n) '\nEOF\n"},
		{`echo $(echo "$(echo ")")")`, `echo "$(echo ")")"`},
		{`echo $(echo ${x:-)} $((1 + (2))))`, `echo ${x:-)} $((1 + (2)))`},
	}
	for _, tc := range cases {
		parts := mustParseCommand(t, tc.src).Args[1].Parts
		if len(parts) != 1 || parts[0].Kind != PartCmdSub || parts[0].Text != tc.want {
			t.Errorf("%q: got %#v, want %q", tc.src, parts, tc.want)
		}
	}
}

func TestParse_ProcessSubstitution_KeepsSource(t *testing.T) {
	args := mustParseCommand(t, `diff <(printf "a\n(b)\n") >(wc -l > out.txt)`).Args
	if len(args) != 3 {
		t.Fatalf("got %d args, want 3", len(args))
	}
	if want := []WordPart{{Kind: PartProcSubIn, Text: `printf "a\n(b)\n"`}}; !reflect.DeepEqual(args[1].Parts, want) {
		t.Errorf("got %#v", args[1].Parts)
	}
	if want := []WordPart{{Kind: PartProcSubOut, Text: `wc -l > out.txt`}}; !reflect.DeepEqual(args[2].Parts, want) {
		t.Errorf("got %#v", args[2].Parts)
	}
}

func TestParse_AnsiCQuoting_DecodesEscapes(t *testing.T) {
	parts := mustParseCommand(t, `echo $'a\nb\tc\rd\ae\bf\fv\\\'\"\e\E\x41\x7\u0042\103\0'`).Args[1].Parts
	want := []WordPart{{Kind: PartLiteral, Text: "a\nb\tc\rd\ae\bf\fv\\'\"\x1b\x1bA\x07BC\x00", Quoted: true}}
	if !reflect.DeepEqual(parts, want) {
		t.Fatalf("got %#v", parts)
	}
}

func TestParse_ArithmeticExpansion_KeepsExpression(t *testing.T) {
	args := mustParseCommand(t, `echo $((1 + 2)) "$(( (a + b) * 3 ))" $(( ((x)) + 1 ))`).Args
	want := []WordPart{
		{Kind: PartArith, Text: "1 + 2"},
		{Kind: PartArith, Text: " (a + b) * 3 ", Quoted: true},
		{Kind: PartArith, Text: " ((x)) + 1 "},
	}
	for i, w := range want {
		if parts := args[i+1].Parts; len(parts) != 1 || parts[0] != w {
			t.Errorf("arg %d: got %#v, want %#v", i+1, parts, w)
		}
	}
}

func TestParse_ParameterExpansion_KeepsBody(t *testing.T) {
	args := mustParseCommand(t, `echo ${VAR} ${?} ${VAR:-default} "${VAR:=init}" ${#VAR} ${VAR%%.*} ${VAR#pre} ${VAR/a/b} ${A:-${B:-c}} "${X:-it's}"`).Args
	want := []WordPart{
		{Kind: PartVar, Text: "VAR"},
		{Kind: PartVar, Text: "?"},
		{Kind: PartParamExp, Text: "VAR:-default"},
		{Kind: PartParamExp, Text: "VAR:=init", Quoted: true},
		{Kind: PartParamExp, Text: "#VAR"},
		{Kind: PartParamExp, Text: "VAR%%.*"},
		{Kind: PartParamExp, Text: "VAR#pre"},
		{Kind: PartParamExp, Text: "VAR/a/b"},
		{Kind: PartParamExp, Text: "A:-${B:-c}"},
		{Kind: PartParamExp, Text: "X:-it's", Quoted: true},
	}
	for i, w := range want {
		if parts := args[i+1].Parts; len(parts) != 1 || parts[0] != w {
			t.Errorf("arg %d: got %#v, want %#v", i+1, parts, w)
		}
	}
}

func TestParse_PipelineNegation_RequiresUnquotedBang(t *testing.T) {
	if pl := mustParsePipeline(t, `! false`); !pl.Negated || pl.Commands[0].Args[0].Raw != "false" {
		t.Errorf("got %#v", pl)
	}
	if pl := mustParsePipeline(t, `! cmd1 | cmd2`); !pl.Negated || len(pl.Commands) != 2 {
		t.Errorf("got %#v", pl)
	}
	if pl := mustParsePipeline(t, `"!" arg`); pl.Negated {
		t.Errorf("a quoted bang must not negate")
	}
}

func TestParse_BraceExpansion_StaysOneWord(t *testing.T) {
	cases := []struct {
		src  string
		want []string
	}{
		{`echo file_{a,b}.go {1..3} x{'a b',"c,d"}y`, []string{"echo", "file_{a,b}.go", "{1..3}", `x{'a b',"c,d"}y`}},
		{`echo {$A,{b,c}}`, []string{"echo", "{$A,{b,c}}"}},
	}
	for _, tc := range cases {
		args := mustParseCommand(t, tc.src).Args
		if got := rawWords(args); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %q, want %q", tc.src, got, tc.want)
		}
		for _, w := range args[1:] {
			if !w.HasBraces {
				t.Errorf("%q: word %q must be marked for brace expansion", tc.src, w.Raw)
			}
		}
	}
	loop := mustParse(t, `for x in {1..4} { echo {a,b} }`)[0].(*ForStmt)
	if len(loop.Items) != 1 || len(loop.Body) != 1 {
		t.Errorf("got items %q and %d body statements", rawWords(loop.Items), len(loop.Body))
	}
}

func TestParse_BlockBodies_StartAtBraceInEveryPosition(t *testing.T) {
	for _, src := range []string{
		`if true {echo a}`, `if true { echo a}`, `if true {}`, "if true\n{ echo a }", `if x {echo a}else {echo b}`, `if x { a } else { b }`,
		`if find . -exec echo {} + { echo a }`, `if git show stash@{0} { echo a }`, `while x {echo {a,b}}`,
		`for x in a b {echo $x}`, `for x in {} {a,b} { echo $x }`, `for x in a {}`,
		`fn f {echo a}`, `fn f() {}`, `fn f(a, b) { echo ${a}}`, `def f a b { echo a,b }`,
		`try {a} catch {b}`, `try {} catch e {}`, `sandbox {echo a}`, `sandbox --ro {}`,
		`if true { git stash drop stash@{0} }`, `if true { echo {} }`, `if true { echo a{b}c; watch { ps } }`,
	} {
		if stmts := mustParse(t, src); len(stmts) != 1 {
			t.Errorf("%q: got %d statements, want 1", src, len(stmts))
		}
	}
}

func TestParse_BraceAtCommandPosition_Fails(t *testing.T) {
	for _, src := range []string{`{ echo a }`, `{echo a}`, `true && { echo a }`, `echo a | { cat }`, `}`, `echo a; }`} {
		_, err := Parse(src)
		assertPositionedError(t, src, err)
	}
}

func TestParse_DoubleBracket_TakesOperatorsAsArguments(t *testing.T) {
	cases := []struct {
		src       string
		want      []string
		redirects int
	}{
		{`[[ -n a && ( b < c || d > e ) ]]`, []string{"[[", "-n", "a", "&&", "(", "b", "<", "c", "||", "d", ">", "e", ")", "]]"}, 0},
		{`[[ $x == "a && b" ]] > out`, []string{"[[", "$x", "==", `"a && b"`, "]]"}, 1},
		{"[[ a &&\n b ]]", []string{"[[", "a", "&&", "b", "]]"}, 0},
	}
	for _, tc := range cases {
		cmd := mustParseCommand(t, tc.src)
		if got := rawWords(cmd.Args); !reflect.DeepEqual(got, tc.want) || len(cmd.Redirects) != tc.redirects {
			t.Errorf("%q: got %q with %d redirects, want %q with %d", tc.src, got, len(cmd.Redirects), tc.want, tc.redirects)
		}
	}
	list, ok := mustParse(t, `[[ a && b ]] && echo c || echo d`)[0].(*ListStmt)
	if !ok || list.Op != "||" {
		t.Fatalf("operators after ]] must join statements: %#v", list)
	}
}

func TestParse_RawArgCommands_KeepSourceUpToRedirect(t *testing.T) {
	cases := []struct {
		src       string
		stage     int
		want      string
		redirects int
	}{
		{`open a | where (v > 1 && w < 2) or name == "a|b;c"`, 1, `(v > 1 && w < 2) or name == "a|b;c"`, 0},
		{`open a | where v >= 1 2>/dev/null | take 1`, 1, `v >= 1`, 1},
		{`open a | where v > 1 >> out.csv`, 1, `v > 1`, 1},
		{`open a | where v > 1 &> out.csv`, 1, `v > 1`, 1},
		{`open a | where v > 1 >&2`, 1, `v > 1`, 1},
		{"open a | where v > 1 # it's a comment\n", 1, `v > 1`, 0},
		{"open a | where (v > 1 and # note\n w < 2)", 1, "(v > 1 and \n w < 2)", 0},
		{"open a | where v > 1 \\\n and w < 2", 1, "v > 1  and w < 2", 0},
		{`open a | agg n=count(), total=sum(v) by g | sort n`, 1, `n=count(), total=sum(v) by g`, 0},
		{`open a | derive d = v * 2 &`, 1, `d = v * 2`, 0},
		{`open a | each --parallel=2 { echo "$row.x"; echo '}' | cat } | take 1`, 1, `--parallel=2 { echo "$row.x"; echo '}' | cat }`, 0},
		{`where`, 0, ``, 0},
	}
	for _, tc := range cases {
		cmd := mustParsePipeline(t, tc.src).Commands[tc.stage]
		if !cmd.HasRawArgs() || cmd.RawArgs != tc.want || len(cmd.Redirects) != tc.redirects {
			t.Errorf("%q: got RawArgs %q with %d redirects, want %q with %d", tc.src, cmd.RawArgs, len(cmd.Redirects), tc.want, tc.redirects)
		}
	}
	if cmd := mustParseCommand(t, `echo where v > 1`); cmd.HasRawArgs() || cmd.RawArgs != "" {
		t.Errorf("only the command name selects raw arguments, got %q", cmd.RawArgs)
	}
}

func TestParse_RawArgsInsideBlock_EndAtClosingBrace(t *testing.T) {
	stmt := mustParse(t, `if true { open a | where v > 1 }`)[0].(*IfStmt)
	cmd := stmt.Body[0].(*PipelineStmt).Pipeline.Commands[1]
	if cmd.RawArgs != "v > 1" {
		t.Fatalf("got %q", cmd.RawArgs)
	}
	cond := mustParse(t, `if open a | where v > 1 { echo hi }`)[0].(*IfStmt).Cond.Command
	if cmd := cond.(*PipelineStmt).Pipeline.Commands[1]; cmd.RawArgs != "v > 1" {
		t.Fatalf("got %q", cmd.RawArgs)
	}
}

func TestParse_RemoteQuery_CollectsOps(t *testing.T) {
	cases := []struct {
		src     string
		stage   int
		stages  int
		wantOps []string
	}{
		{`@w1 ps | where rss > 1GB and name ~= "a|b" | take 3`, 0, 1, []string{"ps", `where rss > 1GB and name ~= "a|b"`, "take 3"}},
		{`$src | @w1 where size > 100 | select name size`, 1, 3, []string{"where size > 100"}},
		{`@w1`, 0, 1, nil},
	}
	for _, tc := range cases {
		pl := mustParsePipeline(t, tc.src)
		remote := pl.Commands[tc.stage].Remote
		if len(pl.Commands) != tc.stages || remote == nil || remote.Node != "w1" || !reflect.DeepEqual(remote.Ops, tc.wantOps) {
			t.Errorf("%q: got %d stages, remote %#v", tc.src, len(pl.Commands), remote)
		}
	}
}

func TestParseCommand_SeveralCommands_Fails(t *testing.T) {
	if cmd, err := ParseCommand(`where (a > 1 && b < 2)`); err != nil || cmd.RawArgs != "(a > 1 && b < 2)" {
		t.Fatalf("got %#v, %v", cmd, err)
	}
	for _, src := range []string{`ls ; rm x`, `ls | cat`, `ls && rm x`, `ls &`, ``} {
		if _, err := ParseCommand(src); err == nil {
			t.Errorf("ParseCommand(%q): expected an error", src)
		}
	}
}

func TestParse_Condition_ChoosesExpressionOrCommand(t *testing.T) {
	expressions := []string{
		`true`, `false`, `null`, `1`, `"a" == "a"`, `'a'`, `$x`, `$x == 1`, `$x > 1 && $y < 2`, `(a > 1)`, `!(a > 1)`, `! $x`,
		`not chk`, `not (a)`, `len(x) == 3`, `x == 1`, `x==1`, `count < 5`, `x>=1`, `x != 1`, `x ~= "a"`, `x - 1 > 0`, `x + 1`,
		`x%2 == 0`, `i-1 > 0`, `x / 2 == 1`, `x * 2 == 4`, `x contains "a"`, `x is null`, `x is not null`, `x and y`, `x or y`,
	}
	commands := []string{
		`chk`, `! chk`, `chk -v`, `chk -1`, `chk --flag`, `chk a b`, `test $x = 2`, `[ 1 = 1 ]`, `[[ -n $x ]]`, `ls /tmp`, `ls *.go`,
		`chk && other`, `chk || other`, `$cmd -v`, `./bin/chk`, `check-all`, `chk 2>/dev/null`, `chk >/dev/null`, `chk | cat`,
		`grep -q "x" f`, `x = 1`, `$(chk) a`,
	}
	for _, keyword := range []string{"if", "while"} {
		for _, src := range expressions {
			if cond := parseConditionOf(t, keyword, src); cond.Expr == nil || cond.Command != nil {
				t.Errorf("%s %q must be an expression", keyword, src)
			}
		}
		for _, src := range commands {
			if cond := parseConditionOf(t, keyword, src); cond.Expr != nil || cond.Command == nil {
				t.Errorf("%s %q must be a command", keyword, src)
			}
		}
	}
}

func parseConditionOf(t *testing.T, keyword, cond string) Condition {
	t.Helper()
	switch stmt := mustParse(t, keyword+" "+cond+" { echo hi }")[0].(type) {
	case *IfStmt:
		return stmt.Cond
	case *WhileStmt:
		return stmt.Cond
	}
	return Condition{}
}

func TestNeedsContinuation(t *testing.T) {
	complete := []string{
		"echo hi", "ls || echo fail", "cat <<EOF\nhello\nEOF", "cat <<EOF\nhello\nEOF\n", "cat <<'EOF'\nhello\nEOF",
		"cat <<-EOF\n\thello\n\tEOF", `cat <<< "hello"`, "echo $#", "echo foo#bar", `echo ${#U}`, `echo "${#U}"`,
		`echo ${#U} # comment`, `echo $'hello\''`, `echo $'a\nb'`, `echo $((1 + 2))`,
		`echo hi # it's`, "echo hi # it's\necho \"a\"", `echo a # (`, `echo a # {`, "if true { # it's\n echo a\n}",
		"echo $(echo a # it's\n)", `echo hi # trailing \`, `echo a )`, `echo "a \\"`, "open a | where v > 1 # it's",
		`echo "a ||"`, `echo 'a &&'`, `echo a # ||`, `echo a # &&`, `echo a # |`, `echo a \|\|`, `echo a{`, `echo {}`,
	}
	incomplete := []string{
		"echo 'open", `echo "open`, "if true { echo hi", "echo $(date", "cat <(echo hi", "ls |", `echo hi \`, "cat <<EOF",
		"cat <<EOF\nhello\n", "cat <<-EOF\n\thello\n EOF", "echo $# |", `echo "hi" $(echo $#`, `echo ${#U`, `{ # comment`,
		`echo $'hello`, `echo $'hello\'`, `echo $((1 + 2`, `echo $((1 + 2)`, "true &&", "false ||", "if (a", "fn f(a,",
		"open a | where (v > 1", `open a | where name == "x`, "open a | each { echo a", "sandbox --ro { ls",
		`echo a \`, "echo a | # comment", "true && # comment", "false || # it's", "false ||\n", "watch { ps", "[[ -n a &&",
	}
	for _, src := range complete {
		if NeedsContinuation(src) {
			t.Errorf("NeedsContinuation(%q) = true, want false", src)
		}
	}
	for _, src := range incomplete {
		if !NeedsContinuation(src) {
			t.Errorf("NeedsContinuation(%q) = false, want true", src)
		}
	}
}

func TestKeywords_EachStartsOrContinuesStatement(t *testing.T) {
	seen := map[string]bool{}
	for _, word := range Keywords() {
		seen[word] = true
	}
	for _, word := range []string{"if", "else", "while", "for", "in", "fn", "def", "try", "catch", "let"} {
		if !seen[word] {
			t.Errorf("Keywords() lacks %q", word)
		}
	}
}

func TestParseExpr_SupportedForms_Parse(t *testing.T) {
	for _, src := range []string{
		`size >= 100MiB and dur < 500ms`,
		`name ~= "^foo" or name startswith "bar" or name endswith ".go"`,
		`col is null or other is not null`,
		`not (a == 1 || b != 2) && !(c <= 3)`,
		`coalesce(len(lower(name)), int(1.5GB / 1024)) + 10 % 3`,
		`if(score > 0.5, upper("ok"), "no")`,
		`msg contains "err"`,
		`now()`,
	} {
		if expr, err := ParseExpr(src); err != nil || expr == nil {
			t.Errorf("ParseExpr(%q) = %v, %v", src, expr, err)
		}
	}
}

func TestParseExpr_MalformedSource_ReportsReason(t *testing.T) {
	cases := map[string]string{
		`a = 1`:                  "did you mean '=='",
		`a ~ "x"`:                "did you mean '~='",
		`a & b`:                  "did you mean '&&'",
		`a | b`:                  "did you mean '||'",
		`a ? b`:                  "unexpected character",
		``:                       "empty expression",
		`(a`:                     "expected ')'",
		`f(a`:                    "expected ')' after function arguments",
		`a is b`:                 "expected 'null'",
		`a b`:                    "unexpected token",
		`5zz`:                    "invalid unit literal",
		`a == "x`:                "unterminated string literal",
		`a == 'x`:                "unterminated single-quoted string",
		`9999999999999999999999`: "invalid integer literal",
	}
	for src, want := range cases {
		if _, err := ParseExpr(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseExpr(%q): got %v, want %q", src, err, want)
		}
	}
}

func TestParseExpr_Precedence_GroupsTighterOperatorsFirst(t *testing.T) {
	expr, err := ParseExpr(`a + 2 * 3 == 7 or b and not c`)
	if err != nil {
		t.Fatal(err)
	}
	or := expr.(*BinaryExpr)
	eq := or.Left.(*BinaryExpr)
	sum := eq.Left.(*BinaryExpr)
	and := or.Right.(*BinaryExpr)
	if or.Op != "or" || eq.Op != "==" || sum.Op != "+" || sum.Right.(*BinaryExpr).Op != "*" || and.Op != "and" {
		t.Fatalf("unexpected tree: %#v", expr)
	}
}

func TestParseExpr_Negation_BindsByOperator(t *testing.T) {
	negated := func(e Expr) Expr { return &UnaryExpr{Op: "not", Right: e} }
	a, b := &IdentExpr{Name: "a"}, &IdentExpr{Name: "b"}
	greater := &BinaryExpr{Op: ">", Left: a, Right: b}
	cases := []struct {
		src  string
		want Expr
	}{
		{`not a > b`, negated(greater)},
		{`not a is null`, negated(&IsNullExpr{Target: a})},
		{`not a contains b`, negated(&BinaryExpr{Op: "contains", Left: a, Right: b})},
		{`not a > b and b`, &BinaryExpr{Op: "and", Left: negated(greater), Right: b}},
		{`a or not a > b`, &BinaryExpr{Op: "or", Left: a, Right: negated(greater)}},
		{`not not a > b`, negated(negated(greater))},
		{`!a > b`, &BinaryExpr{Op: ">", Left: negated(a), Right: b}},
	}
	for _, tc := range cases {
		got, err := ParseExpr(tc.src)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParseExpr(%q) = %#v, %v", tc.src, got, err)
		}
	}
}

func TestParseExpr_UnitLiterals_ConvertToBaseUnit(t *testing.T) {
	cases := []struct {
		src  string
		want LiteralExpr
	}{
		{`1.5GB`, LiteralExpr{Kind: LitBytes, Raw: "1.5GB", I64: 1_500_000_000}},
		{`500ms`, LiteralExpr{Kind: LitDuration, Raw: "500ms", I64: 500_000_000}},
		{`2µs`, LiteralExpr{Kind: LitDuration, Raw: "2µs", I64: 2_000}},
		{`1.25`, LiteralExpr{Kind: LitFloat, Raw: "1.25", F64: 1.25}},
	}
	for _, tc := range cases {
		expr, err := ParseExpr(tc.src)
		if err != nil {
			t.Errorf("ParseExpr(%q): %v", tc.src, err)
			continue
		}
		if got := *expr.(*LiteralExpr); got != tc.want {
			t.Errorf("ParseExpr(%q) = %#v, want %#v", tc.src, got, tc.want)
		}
	}
}

func TestParse_SpecialStarAndMultilineBlockHeaders(t *testing.T) {
	cmd := mustParseCommand(t, `echo "$*" $*`)
	if len(cmd.Args) != 3 {
		t.Fatalf("got %d args, want 3", len(cmd.Args))
	}
	wantQuoted := []WordPart{{Kind: PartVar, Text: "*", Quoted: true}}
	wantUnquoted := []WordPart{{Kind: PartVar, Text: "*", Quoted: false}}
	if !reflect.DeepEqual(cmd.Args[1].Parts, wantQuoted) {
		t.Errorf("quoted $*: got %#v, want %#v", cmd.Args[1].Parts, wantQuoted)
	}
	if !reflect.DeepEqual(cmd.Args[2].Parts, wantUnquoted) {
		t.Errorf("unquoted $*: got %#v, want %#v", cmd.Args[2].Parts, wantUnquoted)
	}
	stmts := mustParse(t, "for x in 1 2\n{\n echo $x\n}\nfn f(a)\n{\n echo $a\n}\n")
	if len(stmts) != 2 {
		t.Fatalf("got %d statements, want 2", len(stmts))
	}
}
