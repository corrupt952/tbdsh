package main

import (
	"strings"
	"testing"
)

func TestRedactSecrets_SecretSet_HidesValueOnly(t *testing.T) {
	cases := []struct{ in, want string }{
		{"ls -la", "ls -la"},
		{"secret list", "secret list"},
		{"secret set API_TOKEN supersecret123", "secret set API_TOKEN <redacted>"},
		{`secret set K "a;b"`, "secret set K <redacted>"},
		{"echo ok; secret set DB_PASS s3cr3t", "echo ok; secret set DB_PASS <redacted>"},
		{"true && secret set K v", "true && secret set K <redacted>"},
		{"false || secret set K v", "false || secret set K <redacted>"},
		{"echo v | secret set K v", "echo v | secret set K <redacted>"},
		{"FOO=1 BAR=2 secret set API_KEY s3cr3t", "FOO=1 BAR=2 secret set API_KEY <redacted>"},
		{"secret set A val1\nenv-apply '{\"B\":\"val2\"}'", "secret set A <redacted>\nenv-apply <redacted>"},
	}
	for _, c := range cases {
		if got := redactSecrets(c.in); got != c.want {
			t.Errorf("redactSecrets(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRedactSecrets_EnvApply_KeepsFlagsAndHidesPayload(t *testing.T) {
	cases := []struct{ in, want string }{
		{"env-apply", "env-apply"},
		{"env-apply --scoped", "env-apply --scoped"},
		{"env-apply -q --no-tx", "env-apply -q --no-tx"},
		{"env-apply --format nu -q --no-tx", "env-apply --format nu -q --no-tx"},
		{"mise hook-env -s nu | env-apply -q --no-tx", "mise hook-env -s nu | env-apply -q --no-tx"},
		{`env-apply '{"API_TOKEN":"s3cr3t"}'`, "env-apply <redacted>"},
		{`env-apply --scoped '{"K":"v"}'`, "env-apply --scoped <redacted>"},
		{`echo ok && env-apply '{"A":"1;2"}'`, "echo ok && env-apply <redacted>"},
		{"env-apply -q --format nu 'set,SECRET,topsecret'", "env-apply -q --format nu <redacted>"},
		{`env-apply -f=json --no-tx '{"TOK":"abc"}'`, "env-apply -f=json --no-tx <redacted>"},
		{"env-apply -f 'set,SECRET,123'", "env-apply -f <redacted>"},
		{"env-apply -- 'set,SECRET,123'", "env-apply <redacted>"},
		{"echo 'set,SECRET,val' | env-apply -q --no-tx", "echo <redacted> | env-apply -q --no-tx"},
		{`printf '{"API_KEY":"s3cr3t"}' | env-apply`, "printf <redacted> | env-apply"},
	}
	for _, c := range cases {
		if got := redactSecrets(c.in); got != c.want {
			t.Errorf("redactSecrets(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRedactSecrets_HereDoc_HidesBodyAndKeepsDelimiter(t *testing.T) {
	cases := []struct{ in, want string }{
		{"env-apply <<'EOF'\n{\"SECRET\":\"val\"}\nEOF", "env-apply <<'EOF'\n<redacted>\nEOF"},
		{"env-apply <<EOF\nset,A,one\nset,B,two\nEOF", "env-apply <<EOF\n<redacted>\nEOF"},
		{"env-apply <<-EOF\n\tset,A,one\n\tEOF\necho done", "env-apply <<-EOF\n<redacted>\n\tEOF\necho done"},
		{"env-apply <<< 'set,A,one'", "env-apply <<< <redacted>"},
		{"cat <<EOF\nplain\nEOF", "cat <<EOF\nplain\nEOF"},
	}
	for _, c := range cases {
		if got := redactSecrets(c.in); got != c.want {
			t.Errorf("redactSecrets(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRedactSecrets_ValueInsideAnotherConstruct_IsHidden(t *testing.T) {
	sources := []string{
		"sandbox --ro { secret set K topsecret }",
		`eval "secret set K topsecret"`,
		"eval secret set K topsecret",
		"if true { secret set K topsecret }",
		"if true { echo ok } else { secret set K topsecret }",
		"for i in 1 2 { secret set K topsecret }",
		"while false { secret set K topsecret }",
		"fn f() { secret set K topsecret }",
		"try { secret set K topsecret } catch e { echo $e }",
		"try { echo ok } catch e { secret set K topsecret }",
		"ls | each { secret set K topsecret }",
		"let x = secret set K topsecret",
		"echo $(secret set K topsecret)",
		"X=$(secret set K topsecret) ls",
		"cat <(secret set K topsecret)",
		`"secret" 'set' K topsecret`,
		"secret set K topsecret > log.txt",
		"secret set K topsecret &",
	}
	for _, src := range sources {
		if got := redactSecrets(src); strings.Contains(got, "topsecret") {
			t.Errorf("redactSecrets(%q) = %q, which still shows the value", src, got)
		}
	}
}

func TestRedactSecrets_SyntaxError_HidesEverythingFromTheSecretCommand(t *testing.T) {
	cases := []struct{ in, want string }{
		{"echo ok; secret set K 'topsecret", "echo ok; <redacted>"},
		{"env-apply '{\"K\":\"topsecret\"", "<redacted>"},
		{"echo 'unterminated", "echo 'unterminated"},
	}
	for _, c := range cases {
		if got := redactSecrets(c.in); got != c.want {
			t.Errorf("redactSecrets(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
