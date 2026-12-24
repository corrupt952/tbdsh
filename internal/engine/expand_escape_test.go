package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExpandWords_BackslashEscapedPatternCharacter_StaysLiteral(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for src, want := range map[string]string{
		`echo \*`:        "*\n",
		`echo \*.txt`:    "*.txt\n",
		`echo \?.txt`:    "?.txt\n",
		`echo \[ab].txt`: "[ab].txt\n",
		`echo \~`:        "~\n",
		`echo \~/x`:      "~/x\n",
		`echo \あ*`:       "あ*\n",
		`x=\~; echo $x`:  "~\n",
	} {
		var stdout, stderr bytes.Buffer
		session := NewSession(Options{Stdout: &stdout, Stderr: &stderr})
		session.cwd = dir
		res := session.Exec(context.Background(), src)
		if res.Err != nil || stdout.String() != want {
			t.Errorf("%s: stdout = %q, stderr = %q, err = %v, want %q", src, stdout.String(), stderr.String(), res.Err, want)
		}
	}
}
