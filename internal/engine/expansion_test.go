package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPipeline_StageWithSideEffect_ExpandsOnce(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"arithmetic before external", `i=0; echo $((i++)) | cat; echo $i`, "0\n1\n"},
		{"arithmetic between externals", `i=0; printf "%s\n" $((i++)) | cat | cat; echo $i`, "0\n1\n"},
		{"arithmetic in later stage", `i=0; printf "a\nb\n" | tail -n $((++i)); echo $i`, "b\n1\n"},
		{"arithmetic in take", `i=0; printf "a\nb\n" | take $((++i)) | to-csv; echo $i`, "line\na\n1\n"},
		{"inline environment", `i=0; V=$((++i)) sh -c 'echo $V' | cat; echo $i`, "1\n1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runShell(t, "", tc.script)
			if got.stdout != tc.want {
				t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, tc.want, got.stderr, got.result.Err)
			}
		})
	}
}

func TestPipeline_CommandSubstitutionWithSideEffect_RunsOnce(t *testing.T) {
	dir := t.TempDir()
	got := runShell(t, dir, `echo $(echo side >> side.txt; echo v) | cat`)
	if got.stdout != "v\n" {
		t.Fatalf("stdout=%q stderr=%q", got.stdout, got.stderr)
	}
	data, err := os.ReadFile(filepath.Join(dir, "side.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "side\n" {
		t.Fatalf("substitution ran %d times", strings.Count(string(data), "side"))
	}
}

func TestExpandWords_Splitting_MatchesZsh(t *testing.T) {
	const show = `fn show() { printf "<%s>" $# ; for a in "$@" { printf "<%s>" "$a" }; echo "" }; `
	const pass = show + `fn pass() { BODY }; pass a "b c" "" d`
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"unquoted substitution splits", show + `show $(echo a b)`, "<2><a><b>\n"},
		{"unquoted substitution splits on newline and tab", show + `show $(printf 'a\tb\nc\n\n d')`, "<4><a><b><c><d>\n"},
		{"quoted substitution stays whole", show + `show "$(echo a b)"`, "<1><a b>\n"},
		{"empty substitution gives no word", show + `show $(true)`, "<0>\n"},
		{"quoted empty substitution gives one word", show + `show "$(true)"`, "<1><>\n"},
		{"substitution joins adjacent text", show + `show x$(echo a b)y`, "<2><xa><by>\n"},
		{"substitution with outer blanks separates adjacent text", show + `show x$(echo " a b ")y`, "<4><x><a><b><y>\n"},
		{"quoted and unquoted substitution join", show + `show "$(echo a b)"z$(echo c d)`, "<2><a bzc><d>\n"},
		{"variable does not split", show + `x="a b"; show $x`, "<1><a b>\n"},
		{"empty variable gives no word", show + `x=; show $x`, "<0>\n"},
		{"quoted empty variable gives one word", show + `x=; show "$x"`, "<1><>\n"},
		{"empty string literal gives one word", show + `show "" ''`, "<2><><>\n"},
		{"unquoted args drop empty words", strings.Replace(pass, "BODY", `show $@`, 1), "<3><a><b c><d>\n"},
		{"quoted args keep every word", strings.Replace(pass, "BODY", `show "$@"`, 1), "<4><a><b c><><d>\n"},
		{"quoted args join adjacent text", strings.Replace(pass, "BODY", `show x"$@"y`, 1), "<4><xa><b c><><dy>\n"},
		{"no args give no word", show + `fn pass() { show $@; show "$@" }; pass`, "<0>\n<0>\n"},
		{"args in assignment stay whole", strings.Replace(pass, "BODY", `z=$@; show "$z"`, 1), "<1><a b c  d>\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runShell(t, "", tc.script)
			if got.stdout != tc.want {
				t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, tc.want, got.stderr, got.result.Err)
			}
		})
	}
}

func TestForItems_UnquotedSubstitution_IteratesPerWord(t *testing.T) {
	got := runShell(t, "", `for x in $(printf '1 2\n3') "$(echo 4 5)" { echo "it=$x" }`)
	if got.stdout != "it=1\nit=2\nit=3\nit=4 5\n" {
		t.Fatalf("got %q", got.stdout)
	}
}

func TestAssignment_UnquotedSubstitution_StaysWhole(t *testing.T) {
	got := runShell(t, "", `x=$(echo a b); export Y=$(echo c d); fn f() { local z=$(echo e f); echo "$z" }; echo "$x"; echo "$Y"; f`)
	if got.stdout != "a b\nc d\ne f\n" {
		t.Fatalf("got %q (stderr=%q)", got.stdout, got.stderr)
	}
}

func TestHereDoc_UnquotedDelimiter_ExpandsLikeDoubleQuotes(t *testing.T) {
	got := runShell(t, "", "N=3; cat <<EOF\n$(echo a  b) $((N + 1)) ${X:-dflt} ${N}x \"q\" it's \\$N \\\\ \\n $\nEOF\n")
	want := "a b 4 dflt 3x \"q\" it's $N \\ \\n $\n"
	if got.stdout != want {
		t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, want, got.stderr, got.result.Err)
	}
}

func TestHereDoc_QuotedDelimiter_KeepsBodyLiteral(t *testing.T) {
	got := runShell(t, "", "cat <<'EOF'\n$(echo a) $((1 + 1)) ${X:-d} \\$N\nEOF\n")
	want := "$(echo a) $((1 + 1)) ${X:-d} \\$N\n"
	if got.stdout != want {
		t.Fatalf("got %q, want %q", got.stdout, want)
	}
}
