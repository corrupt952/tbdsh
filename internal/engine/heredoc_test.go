package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newHereDocTestSession(t *testing.T) (*Session, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	s := NewSession(Options{
		Stdin:  bytes.NewReader(nil),
		Stdout: &stdout,
		Stderr: &stderr,
		Format: "table",
	})
	return s, &stdout, &stderr
}

func TestHereDocExpansionAndQuoting(t *testing.T) {
	ctx := context.Background()

	t.Run("unquoted expands vars", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		s.SetEnv("NAME", "tbdsh")
		res := s.Exec(ctx, "cat <<EOF\nhello $NAME and ${NAME} \\$NAME\nEOF\n")
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "hello tbdsh and tbdsh $NAME\n" {
			t.Fatalf("got %q, want %q", got, "hello tbdsh and tbdsh $NAME\n")
		}
	})

	t.Run("single quoted literal", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		s.SetEnv("NAME", "tbdsh")
		res := s.Exec(ctx, "cat <<'EOF'\nhello $NAME ${NAME}\nEOF\n")
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "hello $NAME ${NAME}\n" {
			t.Fatalf("got %q, want %q", got, "hello $NAME ${NAME}\n")
		}
	})

	t.Run("double quoted literal", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		s.SetEnv("NAME", "tbdsh")
		res := s.Exec(ctx, "cat <<\"EOF\"\nhello $NAME\nEOF\n")
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "hello $NAME\n" {
			t.Fatalf("got %q, want %q", got, "hello $NAME\n")
		}
	})

	t.Run("tab stripped", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, "cat <<-EOF\n\t\talpha\n\tbeta\n\tEOF\n")
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "alpha\nbeta\n" {
			t.Fatalf("got %q, want %q", got, "alpha\nbeta\n")
		}
	})

	t.Run("herestring", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		s.SetEnv("USER", "alice")
		res := s.Exec(ctx, `cat <<< "hello $USER"`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "hello alice\n" {
			t.Fatalf("got %q, want %q", got, "hello alice\n")
		}
	})
}

func TestHereDocBuiltinsAndPipelines(t *testing.T) {
	ctx := context.Background()

	t.Run("from-json piped to where", func(t *testing.T) {
		s, _, errBuf := newHereDocTestSession(t)
		src := "from-json <<EOF | where x > 1\n[{\"name\":\"a\",\"x\":1},{\"name\":\"b\",\"x\":2},{\"name\":\"c\",\"x\":3}]\nEOF\n"
		res := s.Exec(ctx, src)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if res.Table == nil || res.Table.RowCount() != 2 {
			t.Fatalf("expected 2 rows, got tbl=%v", res.Table)
		}
	})

	t.Run("from-yaml heredoc", func(t *testing.T) {
		s, _, errBuf := newHereDocTestSession(t)
		src := "from-yaml <<EOF\n- name: foo\n  val: 10\n- name: bar\n  val: 20\nEOF\n"
		res := s.Exec(ctx, src)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if res.Table == nil || res.Table.RowCount() != 4 {
			t.Fatalf("expected 4 key/value rows, got tbl=%v", res.Table)
		}
	})

	t.Run("from-csv heredoc", func(t *testing.T) {
		s, _, errBuf := newHereDocTestSession(t)
		src := "from-csv <<EOF\nk,v\na,1\nb,2\nEOF\n"
		res := s.Exec(ctx, src)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if res.Table == nil || res.Table.RowCount() != 2 {
			t.Fatalf("expected 2 rows, got tbl=%v", res.Table)
		}
	})

	t.Run("cat heredoc piped to wc -l", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		src := "cat <<EOF | wc -l\none\ntwo\nthree\nEOF\n"
		res := s.Exec(ctx, src)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := strings.TrimSpace(out.String()); got != "3" {
			t.Fatalf("got %q, want %q", got, "3")
		}
	})

	t.Run("statement after heredoc", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		src := "cat <<EOF\nfirst\nEOF\necho second\n"
		res := s.Exec(ctx, src)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "first\nsecond\n" {
			t.Fatalf("got %q, want %q", got, "first\nsecond\n")
		}
	})
}

func TestProcessSubstitution(t *testing.T) {
	ctx := context.Background()

	t.Run("cat procsub in", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, `cat <(echo hi)`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "hi\n" {
			t.Fatalf("got %q, want %q", got, "hi\n")
		}
	})

	t.Run("diff two procsub ins", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, `diff <(printf "a\nb\n") <(printf "a\nc\n")`)
		if res.Err != nil {
			t.Fatalf("exec err=%v stderr=%s", res.Err, errBuf.String())
		}
		if res.ExitCode != 1 {
			t.Fatalf("expected diff exit code 1, got %d (stdout=%q stderr=%q)", res.ExitCode, out.String(), errBuf.String())
		}
		got := out.String()
		if !strings.Contains(got, "b") || !strings.Contains(got, "c") {
			t.Fatalf("unexpected diff output: %q", got)
		}
	})

	t.Run("from-csv procsub in", func(t *testing.T) {
		s, _, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, `from-csv <(printf "k,v\na,1\nb,2\n")`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if res.Table == nil || res.Table.RowCount() != 2 {
			t.Fatalf("expected 2 rows, got tbl=%v", res.Table)
		}
	})

	t.Run("procsub out with builtin tee", func(t *testing.T) {
		tmp := t.TempDir()
		outFile := filepath.Join(tmp, "out.txt")
		installOnly(t, map[string]string{"wc": `PATH=/usr/bin:/bin exec wc "$@"`, "printf": `printf "$@"`})
		s, out, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, `printf "a\nb\nc\n" | tee >(wc -l > `+outFile+`)`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "a\nb\nc\n" {
			t.Fatalf("unexpected builtin tee stdout: %q", got)
		}
		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("read out.txt: %v", err)
		}
		if got := strings.TrimSpace(string(data)); got != "3" {
			t.Fatalf("out.txt got %q, want %q", got, "3")
		}
	})

	t.Run("procsub out with external tee", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		teePath, err := s.lookPath("tee")
		if err != nil {
			t.Skip("external tee not found on PATH")
		}
		tmp := t.TempDir()
		outFile := filepath.Join(tmp, "out.txt")
		res := s.Exec(ctx, `printf "a\nb\nc\n" | `+teePath+` >(wc -l > `+outFile+`)`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "a\nb\nc\n" {
			t.Fatalf("unexpected external tee stdout: %q", got)
		}
		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("read out.txt: %v", err)
		}
		if got := strings.TrimSpace(string(data)); got != "3" {
			t.Fatalf("out.txt got %q, want %q", got, "3")
		}
	})

	t.Run("temp dirs cleaned up", func(t *testing.T) {
		before, _ := filepath.Glob(filepath.Join(os.TempDir(), "tbdsh-procsub-*"))
		s, _, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, `cat <(echo cleanup-check)`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		after, _ := filepath.Glob(filepath.Join(os.TempDir(), "tbdsh-procsub-*"))
		if len(after) > len(before) {
			t.Fatalf("leaked temp dirs: before=%v after=%v", before, after)
		}
	})

	t.Run("limitedBuffer enforces cap", func(t *testing.T) {
		b := &limitedBuffer{max: 8}
		if _, err := b.Write([]byte("12345")); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, err := b.Write([]byte("6789")); err == nil {
			t.Fatalf("expected error exceeding max buffer")
		}
	})

	t.Run("redirect in from procsub", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, `cat < <(echo hi)`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "hi\n" {
			t.Fatalf("got %q, want %q", got, "hi\n")
		}
	})

	t.Run("redirect out to procsub", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, `echo hi > >(cat)`)
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "hi\n" {
			t.Fatalf("got %q, want %q", got, "hi\n")
		}
	})

	t.Run("sandbox ro blocks procsub", func(t *testing.T) {
		s, _, _ := newHereDocTestSession(t)
		res := s.Exec(ctx, `sandbox --ro { echo <(echo hi) }`)
		if res.Err == nil && res.ExitCode == 0 {
			t.Fatalf("expected sandbox --ro to block process substitution")
		}
		if res.Err == nil || !strings.Contains(res.Err.Error(), "process substitution disabled") {
			t.Fatalf("unexpected error: code=%d err=%v", res.ExitCode, res.Err)
		}
	})

	t.Run("heredoc backslash unescape without dollar", func(t *testing.T) {
		s, out, errBuf := newHereDocTestSession(t)
		res := s.Exec(ctx, "cat <<EOF\na\\\\b\nEOF\n")
		if res.Err != nil || res.ExitCode != 0 {
			t.Fatalf("exec failed: code=%d err=%v stderr=%s", res.ExitCode, res.Err, errBuf.String())
		}
		if got := out.String(); got != "a\\b\n" {
			t.Fatalf("got %q, want %q", got, "a\\b\n")
		}
	})
}
