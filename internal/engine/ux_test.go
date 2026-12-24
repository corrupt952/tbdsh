package engine

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func newUXTestSession(t *testing.T) (*Session, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errBuf bytes.Buffer
	sess := NewSession(Options{
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Format: "table",
	})
	t.Cleanup(sess.Close)
	return sess, &out, &errBuf
}

func TestHTTPBuiltin(t *testing.T) {
	var gotAuth string
	var gotHeader string
	var gotMethod string
	var gotBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotHeader = r.Header.Get("X-Custom")
		gotMethod = r.Method
		if r.Body != nil {
			var b bytes.Buffer
			_, _ = b.ReadFrom(r.Body)
			gotBody = b.String()
		}
		switch r.URL.Path {
		case "/user":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":42,"user":{"name":"alice","role":"admin"}}`))
		case "/list":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":1,"meta":{"env":"prod"}},{"id":2,"meta":{"env":"dev"}}]`))
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("hello world"))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not found"))
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	sess, out, _ := newUXTestSession(t)

	res := sess.Exec(ctx, "secret set API_TOKEN super-secret-value")
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("secret set failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if _, leaked := sess.Env()["API_TOKEN"]; leaked {
		t.Fatalf("secret leaked into Env()")
	}

	tbl, code, err := sess.EvalString(ctx, `http get "`+srv.URL+`/user" -H "X-Custom: ok" --secret API_TOKEN --timeout 5s`)
	if err != nil || code != 0 {
		t.Fatalf("http get /user failed: code=%d err=%v", code, err)
	}
	if gotAuth != "Bearer super-secret-value" {
		t.Fatalf("expected Bearer auth header, got %q", gotAuth)
	}
	if gotHeader != "ok" {
		t.Fatalf("expected X-Custom: ok, got %q", gotHeader)
	}
	if tbl == nil || tbl.RowCount() != 1 {
		t.Fatalf("expected 1-row table, got %v", tbl)
	}
	nameIdx := tbl.FindCol("user.name")
	if nameIdx < 0 || tbl.Cols[nameIdx].StrAt(0) != "alice" {
		t.Fatalf("expected flattened user.name=alice, cols=%+v", tbl.Cols)
	}
	idIdx := tbl.FindCol("id")
	if idIdx < 0 || tbl.Cols[idIdx].Type != table.ColI64 || tbl.Cols[idIdx].I64[0] != 42 {
		t.Fatalf("expected typed id=42 (i64), got col=%+v", tbl.Cols[idIdx])
	}
	if _, leaked := sess.Env()["API_TOKEN"]; leaked {
		t.Fatalf("secret leaked into Env() after http")
	}

	tbl, code, err = sess.EvalString(ctx, `http get "`+srv.URL+`/list"`)
	if err != nil || code != 0 || tbl == nil || tbl.RowCount() != 2 {
		t.Fatalf("http get /list failed: tbl=%v code=%d err=%v", tbl, code, err)
	}
	envIdx := tbl.FindCol("meta.env")
	if envIdx < 0 || tbl.Cols[envIdx].StrAt(0) != "prod" || tbl.Cols[envIdx].StrAt(1) != "dev" {
		t.Fatalf("expected meta.env=[prod,dev]")
	}

	tbl, code, err = sess.EvalString(ctx, `http get "`+srv.URL+`/text"`)
	if err != nil || code != 0 || tbl == nil || tbl.RowCount() != 1 {
		t.Fatalf("http get /text failed: tbl=%v code=%d err=%v", tbl, code, err)
	}
	if tbl.FindCol("status") < 0 || tbl.FindCol("content_type") < 0 || tbl.FindCol("body") < 0 {
		t.Fatalf("expected status/content_type/body columns")
	}
	if tbl.Cols[tbl.FindCol("status")].I64[0] != 200 || tbl.Cols[tbl.FindCol("body")].StrAt(0) != "hello world" {
		t.Fatalf("unexpected non-JSON table values")
	}

	out.Reset()
	res = sess.Exec(ctx, `http get "`+srv.URL+`/text" --raw`)
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("http get --raw failed: code=%d err=%v", res.ExitCode, res.Err)
	}
	if out.String() != "hello world" {
		t.Fatalf("expected raw body 'hello world', got %q", out.String())
	}

	_, code, err = sess.EvalString(ctx, `http post "`+srv.URL+`/text" -d "payload"`)
	if err != nil || code != 0 || gotMethod != "POST" || gotBody != "payload" {
		t.Fatalf("http post failed: method=%s body=%q code=%d err=%v", gotMethod, gotBody, code, err)
	}

	for _, m := range []string{"post", "put", "delete"} {
		res = sess.Exec(ctx, `sandbox --ro { http `+m+` "`+srv.URL+`/text" }`)
		if res.Err == nil || !strings.Contains(res.Err.Error(), "sandbox --ro") {
			t.Fatalf("expected sandbox --ro error for http %s, got err=%v", m, res.Err)
		}
	}
	res = sess.Exec(ctx, `sandbox --ro { http get "`+srv.URL+`/text" }`)
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("expected http get to succeed inside sandbox --ro, got code=%d err=%v", res.ExitCode, res.Err)
	}
}

func TestHTTPRedirectStripsSecretAndMaxBytes(t *testing.T) {
	var targetGotAuth string
	var originGotAuth string
	targetHit := false

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHit = true
		targetGotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originGotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/redir":
			http.Redirect(w, r, target.URL+"/final", http.StatusFound)
		case "/big":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("0123456789abcdef"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer origin.Close()

	ctx := context.Background()
	sess, _, _ := newUXTestSession(t)

	if res := sess.Exec(ctx, "secret set REDIR_TOKEN super-secret-redirect-token"); res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("secret set failed: code=%d err=%v", res.ExitCode, res.Err)
	}

	tbl, code, err := sess.EvalString(ctx, `http get "`+origin.URL+`/redir" --secret REDIR_TOKEN`)
	if err != nil || code != 0 || tbl == nil || tbl.RowCount() != 1 {
		t.Fatalf("redirected http get failed: tbl=%v code=%d err=%v", tbl, code, err)
	}
	if !targetHit {
		t.Fatalf("expected redirect target server to be hit")
	}
	if originGotAuth != "Bearer super-secret-redirect-token" {
		t.Fatalf("expected origin to receive Bearer token, got %q", originGotAuth)
	}
	if targetGotAuth != "" {
		t.Fatalf("SECURITY LEAK: cross-host redirect sent Authorization header: %q", targetGotAuth)
	}

	if _, code, err = sess.EvalString(ctx, `http get "`+origin.URL+`/big" --max-bytes 16`); err != nil || code != 0 {
		t.Fatalf("expected --max-bytes 16 to succeed for 16-byte body, got code=%d err=%v", code, err)
	}
	if _, code, err = sess.EvalString(ctx, `http get "`+origin.URL+`/big" --max-bytes 10`); err == nil || code == 0 || !strings.Contains(err.Error(), "--max-bytes") {
		t.Fatalf("expected --max-bytes error for 16-byte body with limit 10, got code=%d err=%v", code, err)
	}
}

func TestFromTOMLAndOpen(t *testing.T) {
	ctx := context.Background()
	sess, _, _ := newUXTestSession(t)

	misePath := filepath.Join("..", "..", "mise.toml")
	if _, err := os.Stat(misePath); err != nil {
		t.Fatalf("mise.toml not found at %s: %v", misePath, err)
	}
	tbl, code, err := sess.EvalString(ctx, `open "`+misePath+`"`)
	if err != nil || code != 0 {
		t.Fatalf("open mise.toml failed: code=%d err=%v", code, err)
	}
	if tbl == nil || tbl.RowCount() < 3 {
		t.Fatalf("expected >= 3 rows from mise.toml, got %v", tbl)
	}
	secIdx, keyIdx, valIdx := tbl.FindCol("section"), tbl.FindCol("key"), tbl.FindCol("value")
	if secIdx < 0 || keyIdx < 0 || valIdx < 0 {
		t.Fatalf("expected section/key/value columns")
	}
	foundBuild := false
	for i := 0; i < tbl.RowCount(); i++ {
		if tbl.Cols[secIdx].StrAt(i) == "tasks.build" && tbl.Cols[keyIdx].StrAt(i) == "run" {
			foundBuild = true
		}
	}
	if !foundBuild {
		t.Fatalf("expected tasks.build.run in parsed mise.toml")
	}
}

func TestFromYAMLAndOpen(t *testing.T) {
	ctx := context.Background()
	sess, _, _ := newUXTestSession(t)
	dir := t.TempDir()
	yamlFile := filepath.Join(dir, "compose.yml")
	content := `version: "3.8"
services:
  web:
    image: nginx:latest
    ports:
      - "8080:80"
`
	if err := os.WriteFile(yamlFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	tbl, code, err := sess.EvalString(ctx, `open "`+yamlFile+`"`)
	if err != nil || code != 0 {
		t.Fatalf("open compose.yml failed: code=%d err=%v", code, err)
	}
	secIdx, keyIdx, valIdx := tbl.FindCol("section"), tbl.FindCol("key"), tbl.FindCol("value")
	foundImg := false
	for i := 0; i < tbl.RowCount(); i++ {
		if tbl.Cols[secIdx].StrAt(i) == "services.web" && tbl.Cols[keyIdx].StrAt(i) == "image" && tbl.Cols[valIdx].StrAt(i) == "nginx:latest" {
			foundImg = true
		}
	}
	if !foundImg {
		t.Fatalf("expected services.web.image=nginx:latest in parsed YAML")
	}
}

func TestSplitColAndParse(t *testing.T) {
	ctx := context.Background()
	sess, _, _ := newUXTestSession(t)
	dir := t.TempDir()

	wsFile := filepath.Join(dir, "ws.txt")
	if err := os.WriteFile(wsFile, []byte("alice 30 true\nbob 25 false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tbl, code, err := sess.EvalString(ctx, `lines "`+wsFile+`" | split-col ws name age active`)
	if err != nil || code != 0 {
		t.Fatalf("split-col ws failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("expected 2 rows, got %d", tbl.RowCount())
	}
	if tbl.Cols[tbl.FindCol("age")].Type != table.ColI64 || tbl.Cols[tbl.FindCol("age")].I64[0] != 30 {
		t.Fatalf("expected typed age=30 (i64)")
	}
	if tbl.Cols[tbl.FindCol("active")].Type != table.ColBool || !tbl.Cols[tbl.FindCol("active")].Bool[0] {
		t.Fatalf("expected typed active=true (bool)")
	}

	logFile := filepath.Join(dir, "app.log")
	if err := os.WriteFile(logFile, []byte("GET /api/v1 200\nPOST /login 401\nignore this line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tbl, code, err = sess.EvalString(ctx, `lines "`+logFile+`" | parse '(?P<method>\w+) (?P<path>\S+) (?P<status>\d+)'`)
	if err != nil || code != 0 {
		t.Fatalf("parse failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("expected 2 matched rows, got %d", tbl.RowCount())
	}
	if tbl.Cols[tbl.FindCol("method")].StrAt(0) != "GET" || tbl.Cols[tbl.FindCol("status")].I64[1] != 401 {
		t.Fatalf("unexpected parse result")
	}
}

func TestHooksSourceEval(t *testing.T) {
	ctx := context.Background()
	sess, out, _ := newUXTestSession(t)
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	res := sess.Exec(ctx, `hook add chpwd "echo CHPWD_FIRED"`)
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("hook add chpwd failed: %v", res.Err)
	}
	res = sess.Exec(ctx, `hook add precmd "echo PRECMD_FIRED"`)
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("hook add precmd failed: %v", res.Err)
	}

	out.Reset()
	sess.Exec(ctx, `hook list`)
	if !strings.Contains(out.String(), "chpwd") || !strings.Contains(out.String(), "precmd") {
		t.Fatalf("hook list missing entries: %q", out.String())
	}

	out.Reset()
	sess.Exec(ctx, `cd "`+sub+`"`)
	if !strings.Contains(out.String(), "CHPWD_FIRED") {
		t.Fatalf("expected chpwd hook to fire on cd, got %q", out.String())
	}

	out.Reset()
	sess.RunPreCmdHooks(ctx)
	if !strings.Contains(out.String(), "PRECMD_FIRED") {
		t.Fatalf("expected precmd hook to fire, got %q", out.String())
	}

	sess.Exec(ctx, `hook clear`)
	sess.Exec(ctx, `hook add chpwd "cd `+dir+`"`)
	res = sess.Exec(ctx, `cd "`+sub+`"`)
	if res.Err != nil {
		t.Fatalf("recursive chpwd should be guarded without error: %v", res.Err)
	}

	sess.Exec(ctx, `hook clear`)
	sess.Exec(ctx, `hook add chpwd "echo CHPWD_FROM_PRECMD"`)
	sess.Exec(ctx, `hook add precmd "cd `+sub+`"`)
	out.Reset()
	sess.RunPreCmdHooks(ctx)
	if !strings.Contains(out.String(), "CHPWD_FROM_PRECMD") {
		t.Fatalf("expected precmd calling cd to fire chpwd, got %q", out.String())
	}

	script := filepath.Join(dir, "init.rsh")
	if err := os.WriteFile(script, []byte("export SOURCED_VAR=yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = sess.Exec(ctx, `source "`+script+`"`)
	if res.Err != nil || sess.getEnv("SOURCED_VAR") != "yes" {
		t.Fatalf("source failed: err=%v val=%q", res.Err, sess.getEnv("SOURCED_VAR"))
	}
	res = sess.Exec(ctx, `eval "export EVAL_VAR=ok"`)
	if res.Err != nil || sess.getEnv("EVAL_VAR") != "ok" {
		t.Fatalf("eval failed: err=%v val=%q", res.Err, sess.getEnv("EVAL_VAR"))
	}
}

func TestDoubleStarGlobAndBraceExpansion(t *testing.T) {
	ctx := context.Background()
	sess, out, _ := newUXTestSession(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"root.go", "a/one.go", "a/b/two.go", "a/b/skip.txt"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sess.Exec(ctx, `cd "`+dir+`"`)

	out.Reset()
	sess.Exec(ctx, `echo file_{a,b,c}.go`)
	got := strings.TrimSpace(out.String())
	if got != "file_a.go file_b.go file_c.go" {
		t.Fatalf("brace expansion mismatch: got %q", got)
	}

	out.Reset()
	sess.Exec(ctx, `echo **/*.go`)
	got = strings.TrimSpace(out.String())
	for _, want := range []string{"root.go", "one.go", "two.go"} {
		if !strings.Contains(got, want) {
			t.Fatalf("**/*.go missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "skip.txt") {
		t.Fatalf("**/*.go should not match skip.txt: %q", got)
	}
}

func TestLiveCompletion(t *testing.T) {
	ctx := context.Background()
	sess, _, _ := newUXTestSession(t)
	dir := t.TempDir()

	heads := filepath.Join(dir, ".git", "refs", "heads")
	if err := os.MkdirAll(filepath.Join(heads, "feat"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(heads, "main"), []byte("0123456789abcdef\n"), 0o644)
	_ = os.WriteFile(filepath.Join(heads, "feat", "ui"), []byte("0123456789abcdef\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "subdir"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "plainfile.txt"), []byte("hi"), 0o644)
	sess.Exec(ctx, `cd "`+dir+`"`)

	pipeCands := sess.Complete("du | ", len("du | "))
	foundWhere := false
	for _, c := range pipeCands {
		if c.Value == "where" && c.Hint == "filter rows" {
			foundWhere = true
		}
	}
	if !foundWhere {
		t.Fatalf("expected 'where' with hint 'filter rows' after '|', got %+v", pipeCands)
	}

	tbl := table.New()
	tbl.AddCol("path", table.ColStr)
	tbl.AddColWithUnit("disk_bytes", table.ColI64, table.UnitBytes)
	sess.mu.Lock()
	sess.lastTable = tbl
	sess.mu.Unlock()

	colCands := sess.Complete("du | where d", len("du | where d"))
	foundDisk := false
	for _, c := range colCands {
		if c.Value == "disk_bytes" && c.Hint == "i64 [bytes]" {
			foundDisk = true
		}
	}
	if !foundDisk {
		t.Fatalf("expected disk_bytes with hint 'i64 [bytes]', got %+v", colCands)
	}

	gitCands := sess.Complete("git ", len("git "))
	hasStatus, hasMain, hasFeatUI := false, false, false
	for _, c := range gitCands {
		if c.Value == "status" {
			hasStatus = true
		}
		if c.Value == "main" && c.Hint == "branch" {
			hasMain = true
		}
		if c.Value == "feat/ui" && c.Hint == "branch" {
			hasFeatUI = true
		}
	}
	if !hasStatus || !hasMain || !hasFeatUI {
		t.Fatalf("expected git status, main, feat/ui; got %+v", gitCands)
	}

	cdCands := sess.Complete("cd ", len("cd "))
	hasDir, hasFile := false, false
	for _, c := range cdCands {
		if c.Value == "subdir/" {
			hasDir = true
		}
		if strings.Contains(c.Value, "plainfile.txt") {
			hasFile = true
		}
	}
	if !hasDir || hasFile {
		t.Fatalf("expected cd to complete dirs only; got %+v", cdCands)
	}
}
