package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/corrupt952/tbdsh/internal/syntax"
)

func TestCommandWords_EverydayCommands_KeepArguments(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		src  string
		want []string
	}{
		{`echo a,b`, []string{"echo", "a,b"}},
		{`echo a=b,c`, []string{"echo", "a=b,c"}},
		{`echo a , b`, []string{"echo", "a", ",", "b"}},
		{`cut -d, -f1 a.csv`, []string{"cut", "-d,", "-f1", "a.csv"}},
		{`sort -t, -k2`, []string{"sort", "-t,", "-k2"}},
		{`select a, b`, []string{"select", "a,", "b"}},
		{`git log --format=%H,%an`, []string{"git", "log", "--format=%H,%an"}},
		{`git show HEAD~1:file`, []string{"git", "show", "HEAD~1:file"}},
		{`git stash drop stash@{0}`, []string{"git", "stash", "drop", "stash@{0}"}},
		{`git log @{u}..HEAD`, []string{"git", "log", "@{u}..HEAD"}},
		{`find . -name '*.go' -exec grep -l x {} +`, []string{"find", ".", "-name", "*.go", "-exec", "grep", "-l", "x", "{}", "+"}},
		{`find . -exec echo {} \;`, []string{"find", ".", "-exec", "echo", "{}", ";"}},
		{`xargs -I{} echo {}`, []string{"xargs", "-I{}", "echo", "{}"}},
		{`xargs -I {} cp {} {}.bak`, []string{"xargs", "-I", "{}", "cp", "{}", "{}.bak"}},
		{`curl -d '{"a":1}' http://localhost/?q=a,b`, []string{"curl", "-d", `{"a":1}`, "http://localhost/?q=a,b"}},
		{`awk '{print $1}'`, []string{"awk", "{print $1}"}},
		{`docker ps --format '{{.Names}}'`, []string{"docker", "ps", "--format", "{{.Names}}"}},
		{`docker ps --format {{.Names}}`, []string{"docker", "ps", "--format", "{{.Names}}"}},
		{`date +%Y-%m-%d,%H`, []string{"date", "+%Y-%m-%d,%H"}},
		{`ssh host 'cd x; ls'`, []string{"ssh", "host", "cd x; ls"}},
		{`make -j8 CC=clang`, []string{"make", "-j8", "CC=clang"}},
		{`tar -C dir -xzf a.tar.gz`, []string{"tar", "-C", "dir", "-xzf", "a.tar.gz"}},
		{`FOO=a,b cmd`, []string{"cmd"}},
		{`echo a{b }x a}b {a b}`, []string{"echo", "a{b", "}x", "a}b", "{a", "b}"}},
		{`echo {a,b} {a,b}{1,2}`, []string{"echo", "a", "b", "a1", "a2", "b1", "b2"}},
		{`echo a{b,c}d x{1..3}`, []string{"echo", "abd", "acd", "x1", "x2", "x3"}},
		{`echo a{b}{c,d} {{x},y}`, []string{"echo", "a{b}c", "a{b}d", "{x}", "y"}},
		{`echo *.{go,md}`, []string{"echo", "a.go", "b.md"}},
		{`watch -n 1s { ps | where rss_bytes > 100MiB }`, []string{"watch", "-n", "1s", "{ ps | where rss_bytes > 100MiB }"}},
		{"watch { echo \"}\" $x; { a }\n}", []string{"watch", "{ echo \"}\" $x; { a }\n}"}},
	}
	s, _, _ := newTestSession(t)
	s.cwd = dir
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			cmd, err := syntax.ParseCommand(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.expanding(context.Background(), io.Discard, nil).commandWords(cmd.Args)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, want %q (err=%v)", got, tc.want, err)
			}
		})
	}
}

func TestExec_CommasAndBraces_ReachCommands(t *testing.T) {
	dir := writeFruitCSV(t)
	cases := []struct {
		script string
		want   string
	}{
		{`cut -d, -f1 a.csv`, "name\napple\nbanana\n"},
		{`open a.csv | select v, name | to-csv`, "v,name\n1,apple\n2,banana\n"},
		{`find . -name a.csv -exec echo {} +`, "./a.csv\n"},
		{`printf 'a\nb\n' | xargs -I{} echo [{}]`, "[a]\n[b]\n"},
		{`V=a,b sh -c 'echo $V'`, "a,b\n"},
		{`fn f(a, b) { echo "$b,$a" }; f 1 2`, "2,1\n"},
		{`if true { echo a,b}`, "a,b\n"},
		{`if false {echo a}else {echo b}`, "b\n"},
		{`fn f { echo {}; echo x{1} }; f`, "{}\nx{1}\n"},
		{`for x in {a,b} {} { echo $x }`, "a\nb\n{}\n"},
		{`if find a.csv -exec true {} + { echo found }`, "found\n"},
		{`if true {}; echo after`, "after\n"},
		{`open a.csv | each { echo "$row.name," } | select stdout | to-csv`, "stdout\n\"apple,\"\n\"banana,\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.script, func(t *testing.T) {
			got := runShell(t, dir, tc.script)
			if got.stdout != tc.want {
				t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, tc.want, got.stderr, got.result.Err)
			}
		})
	}
}

func TestExec_WatchBlock_RunsPipeline(t *testing.T) {
	dir := writeFruitCSV(t)
	got := runShell(t, dir, `watch --count 1 { open a.csv | where v > 1 | select name }`)
	if got.result.Err != nil || got.result.ExitCode != 0 {
		t.Fatalf("code=%d err=%v", got.result.ExitCode, got.result.Err)
	}
	assertInOrder(t, got.stdout, []string{"frame 1", "name", "banana"})
}

func TestDoubleBracket_LogicalOperatorsAndGroups_StayInsideExpression(t *testing.T) {
	cases := []struct {
		script string
		want   string
	}{
		{`[[ -n a && -n b ]] && echo yes`, "yes\n"},
		{`[[ -n a && -z b ]] || echo no`, "no\n"},
		{`[[ -z a || -n b ]] && echo yes`, "yes\n"},
		{`[[ ( -z a || -n b ) && -n c ]] && echo yes`, "yes\n"},
		{`[[ a < b ]] && echo yes`, "yes\n"},
		{`[[ b > a ]] && echo yes`, "yes\n"},
		{`x="a b"; [[ $x == "a b" && -n $x ]] && echo yes`, "yes\n"},
		{`if [[ -n a && -n b ]] { echo yes }`, "yes\n"},
		{"[[ -n a &&\n -n b ]] && echo yes", "yes\n"},
		{`[[ -n a ]] > out.txt; echo $?`, "0\n"},
	}
	for _, tc := range cases {
		t.Run(tc.script, func(t *testing.T) {
			dir := t.TempDir()
			got := runShell(t, dir, tc.script)
			if got.stdout != tc.want {
				t.Fatalf("got %q, want %q (stderr=%q err=%v)", got.stdout, tc.want, got.stderr, got.result.Err)
			}
			for _, name := range []string{"a", "b"} {
				if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
					t.Fatalf("a comparison created the file %q", name)
				}
			}
		})
	}
}

func TestWhere_NotBeforeComparison_NegatesComparison(t *testing.T) {
	dir := writeFruitCSV(t)
	cases := map[string]string{
		`open a.csv | where not v > 1 | to-csv`:                    "name,v\napple,1\n",
		`open a.csv | where not v is null | to-csv`:                "name,v\napple,1\nbanana,2\n",
		`open a.csv | where not v > 1 and name != "x" | to-csv`:    "name,v\napple,1\n",
		`open a.csv | where not name contains "app" | to-csv`:      "name,v\nbanana,2\n",
		`open a.csv | where not (v > 1 or v < 1) | to-csv`:         "name,v\napple,1\n",
		`open a.csv | where not v > 1 or name == "banana"| to-csv`: "name,v\napple,1\nbanana,2\n",
	}
	for script, want := range cases {
		if got := runShell(t, dir, script); got.stdout != want {
			t.Errorf("%q: got %q, want %q (err=%v)", script, got.stdout, want, got.result.Err)
		}
	}
}
