package engine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/corrupt952/tbdsh/internal/formats"
	rnet "github.com/corrupt952/tbdsh/internal/net"
	"github.com/corrupt952/tbdsh/internal/repl"
	"github.com/corrupt952/tbdsh/internal/table"
)

func newTestSession(t *testing.T) (*Session, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errBuf bytes.Buffer
	s := NewSession(Options{
		Stdin:  bytes.NewReader(nil),
		Stdout: &out,
		Stderr: &errBuf,
		Format: "table",
	})
	t.Cleanup(func() { s.Close() })
	return s, &out, &errBuf
}

func TestDataSourcesDUDFLSGrep(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("hello world\nfoo bar\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "beta.log"), []byte("needle here\nanother line\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, _, _ := newTestSession(t)
	ctx := context.Background()

	tbl, code, err := s.EvalString(ctx, fmt.Sprintf("ls -r %q", dir))
	if err != nil || code != 0 {
		t.Fatalf("ls failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() < 3 {
		t.Fatalf("ls -r got %d rows, want >= 3", tbl.RowCount())
	}
	if tbl.Cols[tbl.FindCol("size")].Unit != table.UnitBytes {
		t.Fatalf("ls size column missing UnitBytes")
	}

	duTbl, code, err := s.EvalString(ctx, fmt.Sprintf("du %q -d 1", dir))
	if err != nil || code != 0 {
		t.Fatalf("du failed: code=%d err=%v", code, err)
	}
	if duTbl.RowCount() == 0 {
		t.Fatalf("du returned 0 rows")
	}
	if duTbl.Cols[duTbl.FindCol("disk_bytes")].Unit != table.UnitBytes {
		t.Fatalf("du disk_bytes column missing UnitBytes")
	}

	dfTbl, code, err := s.EvalString(ctx, fmt.Sprintf("df %q", dir))
	if err != nil || code != 0 {
		t.Fatalf("df failed: code=%d err=%v", code, err)
	}
	if dfTbl.RowCount() != 1 {
		t.Fatalf("df path got %d rows, want 1", dfTbl.RowCount())
	}

	grepTbl, code, err := s.EvalString(ctx, fmt.Sprintf("grep -r -i NEEDLE %q", dir))
	if err != nil || code != 0 {
		t.Fatalf("grep failed: code=%d err=%v", code, err)
	}
	if grepTbl.RowCount() != 1 {
		t.Fatalf("grep got %d rows, want 1", grepTbl.RowCount())
	}
	if !strings.Contains(grepTbl.Cols[grepTbl.FindCol("line")].StrAt(0), "needle") {
		t.Fatalf("unexpected grep line: %q", grepTbl.Cols[grepTbl.FindCol("line")].StrAt(0))
	}
}

func TestWhereUnitsNullsAndParallel(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "metrics.csv")
	csvData := strings.Join([]string{
		"host,bytes,dur_ns,note",
		"a,52428800,100000000,ok",
		"b,209715200,800000000,",
		"c,314572800,300000000,warn",
		"d,,600000000,missing",
	}, "\n") + "\n"
	if err := os.WriteFile(csvPath, []byte(csvData), 0o644); err != nil {
		t.Fatal(err)
	}

	s, _, _ := newTestSession(t)
	ctx := context.Background()

	tbl, code, err := s.EvalString(ctx, fmt.Sprintf(`open %q | where bytes > 100MiB and dur_ns >= 500ms`, csvPath))
	if err != nil || code != 0 {
		t.Fatalf("where units failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() != 1 || tbl.Cols[0].StrAt(0) != "b" {
		t.Fatalf("where units got rows=%d, want [b]", tbl.RowCount())
	}

	nullTbl, code, err := s.EvalString(ctx, fmt.Sprintf(`open %q | where note is null or bytes is null`, csvPath))
	if err != nil || code != 0 {
		t.Fatalf("where is null failed: code=%d err=%v", code, err)
	}
	if nullTbl.RowCount() != 2 {
		t.Fatalf("where is null got %d rows, want 2", nullTbl.RowCount())
	}

	big := table.New()
	cID := big.AddCol("id", table.ColI64)
	for i := 0; i < 60000; i++ {
		cID.PushI64(int64(i))
	}
	filtered, err := s.opWhere(big, "id >= 59990")
	if err != nil {
		t.Fatalf("parallel opWhere failed: %v", err)
	}
	if filtered.RowCount() != 10 {
		t.Fatalf("parallel opWhere got %d rows, want 10", filtered.RowCount())
	}
	if filtered.Cols[0].I64[0] != 59990 || filtered.Cols[0].I64[9] != 59999 {
		t.Fatalf("parallel opWhere did not preserve deterministic order")
	}
}

func TestDeriveSortTakeSkipDistinctAndAgg(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "events.csv")
	csvData := strings.Join([]string{
		"host,kind,size,ms",
		"h1,file,100,10",
		"h1,file,200,20",
		"h1,dir,300,30",
		"h2,file,400,40",
		"h2,file,500,50",
		"h2,file,500,50",
	}, "\n") + "\n"
	if err := os.WriteFile(csvPath, []byte(csvData), 0o644); err != nil {
		t.Fatal(err)
	}

	s, _, _ := newTestSession(t)
	ctx := context.Background()

	tbl, code, err := s.EvalString(ctx, fmt.Sprintf(`open %q | derive double = size * 2 | derive tag = upper(kind) | sort double desc | skip 1 | take 2`, csvPath))
	if err != nil || code != 0 {
		t.Fatalf("derive/sort/skip/take failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("got %d rows, want 2", tbl.RowCount())
	}
	if tbl.Cols[tbl.FindCol("double")].I64[0] != 1000 {
		t.Fatalf("expected double=1000, got %d", tbl.Cols[tbl.FindCol("double")].I64[0])
	}
	if tbl.Cols[tbl.FindCol("tag")].StrAt(0) != "FILE" {
		t.Fatalf("expected tag=FILE, got %q", tbl.Cols[tbl.FindCol("tag")].StrAt(0))
	}

	dist, code, err := s.EvalString(ctx, fmt.Sprintf(`open %q | distinct host kind`, csvPath))
	if err != nil || code != 0 {
		t.Fatalf("distinct failed: code=%d err=%v", code, err)
	}
	if dist.RowCount() != 3 {
		t.Fatalf("distinct got %d rows, want 3", dist.RowCount())
	}

	duSrc := table.New()
	duSrc.AddCol("kind", table.ColStr)
	duSrc.AddColWithUnit("disk_bytes", table.ColI64, table.UnitBytes)
	duSrc.Cols[0].PushString("file")
	duSrc.Cols[1].PushI64(1024)
	duSrc.Cols[0].PushString("file")
	duSrc.Cols[1].PushI64(2048)
	duSrc.Cols[0].PushString("dir")
	duSrc.Cols[1].PushI64(4096)
	s.mu.Lock()
	s.tableVars["du_data"] = duSrc
	s.mu.Unlock()

	aggSpace, code, err := s.EvalString(ctx, `$du_data | agg count() sum(disk_bytes) avg(disk_bytes) by kind | sort sum_disk_bytes desc`)
	if err != nil || code != 0 {
		t.Fatalf("space-separated agg failed: code=%d err=%v", code, err)
	}
	if aggSpace.RowCount() != 2 {
		t.Fatalf("agg space got %d rows, want 2", aggSpace.RowCount())
	}
	if aggSpace.Cols[aggSpace.FindCol("sum_disk_bytes")].Unit != table.UnitBytes {
		t.Fatalf("agg sum_disk_bytes did not preserve UnitBytes")
	}
	if aggSpace.Cols[aggSpace.FindCol("avg_disk_bytes")].Unit != table.UnitBytes {
		t.Fatalf("agg avg_disk_bytes did not preserve UnitBytes")
	}

	aggComma, code, err := s.EvalString(ctx, fmt.Sprintf(`open %q | agg n=count(), total=sum(size), p95_ms=p95(ms) by host | sort total desc`, csvPath))
	if err != nil || code != 0 {
		t.Fatalf("comma-separated agg failed: code=%d err=%v", code, err)
	}
	if aggComma.RowCount() != 2 {
		t.Fatalf("agg comma got %d rows, want 2", aggComma.RowCount())
	}
	if aggComma.Cols[aggComma.FindCol("n")].I64[0] != 3 {
		t.Fatalf("expected h2 count=3, got %d", aggComma.Cols[aggComma.FindCol("n")].I64[0])
	}
	if aggComma.Cols[aggComma.FindCol("total")].I64[0] != 1400 {
		t.Fatalf("expected h2 total=1400, got %d", aggComma.Cols[aggComma.FindCol("total")].I64[0])
	}
	if aggComma.Cols[aggComma.FindCol("p95_ms")].F64[0] != 50 {
		t.Fatalf("expected h2 p95_ms=50, got %v", aggComma.Cols[aggComma.FindCol("p95_ms")].F64[0])
	}
}

func TestJoinAndFormatConversions(t *testing.T) {
	dir := t.TempDir()
	leftCSV := filepath.Join(dir, "left.csv")
	rightJSON := filepath.Join(dir, "right.json")
	outJSON := filepath.Join(dir, "out.json")

	if err := os.WriteFile(leftCSV, []byte("id,name\n1,alice\n2,bob\n3,carol\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rightJSON, []byte(`[{"uid":1,"role":"admin"},{"uid":2,"role":"dev"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	s, out, _ := newTestSession(t)
	ctx := context.Background()

	inner, code, err := s.EvalString(ctx, fmt.Sprintf(`open %q | join %q on id=uid`, leftCSV, rightJSON))
	if err != nil || code != 0 {
		t.Fatalf("inner join failed: code=%d err=%v", code, err)
	}
	if inner.RowCount() != 2 {
		t.Fatalf("inner join got %d rows, want 2", inner.RowCount())
	}

	leftJ, code, err := s.EvalString(ctx, fmt.Sprintf(`open %q | join %q on id=uid --left`, leftCSV, rightJSON))
	if err != nil || code != 0 {
		t.Fatalf("left join failed: code=%d err=%v", code, err)
	}
	if leftJ.RowCount() != 3 {
		t.Fatalf("left join got %d rows, want 3", leftJ.RowCount())
	}
	roleIdx := leftJ.FindCol("role")
	if !leftJ.Cols[roleIdx].IsNull(2) {
		t.Fatalf("expected NULL role for unmatched left-join row carol")
	}

	res := s.Exec(ctx, fmt.Sprintf(`open %q | to-csv`, rightJSON))
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("to-csv failed: %v", res.Err)
	}
	if !strings.Contains(out.String(), "uid") || !strings.Contains(out.String(), "role") || !strings.Contains(out.String(), "admin") {
		t.Fatalf("unexpected to-csv output: %q", out.String())
	}
	out.Reset()
	res = s.Exec(ctx, fmt.Sprintf(`open %q | to-json`, leftCSV))
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("to-json failed: %v", res.Err)
	}
	if !strings.Contains(out.String(), `"name":"alice"`) {
		t.Fatalf("unexpected to-json output: %q", out.String())
	}
	res = s.Exec(ctx, fmt.Sprintf(`open %q | write %q`, leftCSV, outJSON))
	if res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("write failed: %v", res.Err)
	}
	if _, err := os.Stat(outJSON); err != nil {
		t.Fatalf("expected output file %s: %v", outJSON, err)
	}
}

func TestExternalCommandsPipesRedirectsAndExpansions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix shell command test")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, out, _ := newTestSession(t)
	ctx := context.Background()
	s.Exec(ctx, fmt.Sprintf("cd %q", dir))

	tbl, code, err := s.EvalString(ctx, `printf "foo\nbar\nbaz\n" | lines | where line startswith "b"`)
	if err != nil || code != 0 {
		t.Fatalf("printf | lines | where failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("expected 2 rows starting with b, got %d", tbl.RowCount())
	}

	fOut := filepath.Join(dir, "out.txt")
	fErr := filepath.Join(dir, "err.txt")
	fAll := filepath.Join(dir, "all.txt")
	s.Exec(ctx, fmt.Sprintf(`echo first > %q`, fOut))
	s.Exec(ctx, fmt.Sprintf(`echo second >> %q`, fOut))
	b, _ := os.ReadFile(fOut)
	if strings.TrimSpace(string(b)) != "first\nsecond" {
		t.Fatalf("unexpected > / >> content: %q", string(b))
	}
	s.Exec(ctx, fmt.Sprintf(`sh -c 'echo out; echo err >&2' 2> %q > %q`, fErr, fOut))
	be, _ := os.ReadFile(fErr)
	bo, _ := os.ReadFile(fOut)
	if strings.TrimSpace(string(be)) != "err" || strings.TrimSpace(string(bo)) != "out" {
		t.Fatalf("2> / > mismatch: out=%q err=%q", string(bo), string(be))
	}
	s.Exec(ctx, fmt.Sprintf(`sh -c 'echo out2; echo err2 >&2' &> %q`, fAll))
	ba, _ := os.ReadFile(fAll)
	if !strings.Contains(string(ba), "out2") || !strings.Contains(string(ba), "err2") {
		t.Fatalf("&> missing output: %q", string(ba))
	}

	out.Reset()
	s.Exec(ctx, "sh -c 'exit 42'\necho $?")
	if strings.TrimSpace(out.String()) != "42" {
		t.Fatalf("expected $? == 42, got %q", out.String())
	}

	out.Reset()
	s.Exec(ctx, `FOO=hello sh -c 'printf "%s" "$FOO"'`)
	if out.String() != "hello" {
		t.Fatalf("inline env var failed: got %q", out.String())
	}
	out.Reset()
	s.Exec(ctx, `echo "sub=$(echo ok)" *.go`)
	got := strings.TrimSpace(out.String())
	if got != "sub=ok a.go b.go" {
		t.Fatalf("cmdsub/glob failed: got %q", got)
	}
}

func TestControlFlowAndScripting(t *testing.T) {
	s, out, _ := newTestSession(t)
	ctx := context.Background()

	script := `
export X=10
if X >= 10 {
	echo big
} else {
	echo small
}
for item in one two {
	echo $item
}
fn greet(name) {
	echo "hi $name"
}
greet tbdsh
try {
	false
} catch err {
	echo "caught:$err"
}
let greeting = echo "stored"
echo $greeting
`
	res := s.Exec(ctx, script)
	if res.Err != nil {
		t.Fatalf("script failed: %v", res.Err)
	}
	got := out.String()
	for _, want := range []string{"big", "one", "two", "hi tbdsh", "caught:", "stored"} {
		if !strings.Contains(got, want) {
			t.Fatalf("script output missing %q; full output:\n%s", want, got)
		}
	}
}

func TestSecretNonLeakageAndSandboxRO(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix env check")
	}
	dir := t.TempDir()
	s, out, _ := newTestSession(t)
	ctx := context.Background()

	s.Exec(ctx, "secret set API_TOKEN supersecret123")
	if _, ok := s.Env()["API_TOKEN"]; ok {
		t.Fatalf("secret leaked into Session.Env()")
	}
	out.Reset()
	s.Exec(ctx, `sh -c 'printf "%s" "$API_TOKEN"'`)
	if out.String() != "" {
		t.Fatalf("secret leaked into child process env: %q", out.String())
	}
	out.Reset()
	s.Exec(ctx, "secret list")
	if strings.Contains(out.String(), "supersecret123") {
		t.Fatalf("secret list leaked value: %q", out.String())
	}
	if !strings.Contains(out.String(), "API_TOKEN=<redacted>") {
		t.Fatalf("expected redacted entry, got %q", out.String())
	}

	target := filepath.Join(dir, "blocked.txt")
	res := s.Exec(ctx, fmt.Sprintf(`sandbox --ro { echo nope > %q }`, target))
	if res.Err == nil || res.ExitCode == 0 {
		t.Fatalf("expected sandbox --ro to reject redirect write")
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatalf("sandbox --ro created file %s", target)
	}

	touchTarget := filepath.Join(dir, "touched.txt")
	res = s.Exec(ctx, fmt.Sprintf(`sandbox --ro { touch %q }`, touchTarget))
	if res.Err == nil || !strings.Contains(res.Err.Error(), "external command 'touch' blocked in read-only scope") {
		t.Fatalf("expected sandbox --ro to block touch, got err=%v code=%d", res.Err, res.ExitCode)
	}
	if _, err := os.Stat(touchTarget); err == nil {
		t.Fatalf("sandbox --ro allowed touch to create %s", touchTarget)
	}

	shTarget := filepath.Join(dir, "sh_bypass.txt")
	res = s.Exec(ctx, fmt.Sprintf(`sandbox --ro { sh -c 'echo x > %q' }`, shTarget))
	if res.Err == nil || !strings.Contains(res.Err.Error(), "external command 'sh' blocked in read-only scope") {
		t.Fatalf("expected sandbox --ro to block sh, got err=%v code=%d", res.Err, res.ExitCode)
	}
	if _, err := os.Stat(shTarget); err == nil {
		t.Fatalf("sandbox --ro allowed sh to create %s", shTarget)
	}
}

func TestRemoteEvalNodeQueryAndNetRoundTrip(t *testing.T) {
	dir := t.TempDir()
	caDir := filepath.Join(dir, "ca")
	if err := rnet.InitCA(caDir); err != nil {
		t.Fatal(err)
	}
	if err := rnet.IssueCert(caDir, "worker1", "server", "127.0.0.1", dir); err != nil {
		t.Fatal(err)
	}
	if err := rnet.IssueCert(caDir, "client", "client", "", dir); err != nil {
		t.Fatal(err)
	}
	workerTLS := rnet.TLSConfig{
		CACertPath: filepath.Join(caDir, "ca.crt"),
		CertPath:   filepath.Join(dir, "worker1.crt"),
		KeyPath:    filepath.Join(dir, "worker1.key"),
	}
	clientTLS := rnet.TLSConfig{
		CACertPath: filepath.Join(caDir, "ca.crt"),
		CertPath:   filepath.Join(dir, "client.crt"),
		KeyPath:    filepath.Join(dir, "client.key"),
	}
	lease, err := rnet.IssueLease(caDir, "test", "w1", []string{"where", "select"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	workerSess, _, _ := newTestSession(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ln, err := rnet.StartWorker(ctx, "127.0.0.1:0", "w1", workerTLS, true, func(hctx context.Context, req rnet.QueryRequest) rnet.QueryResponse {
		payload, _, qerr := workerSess.EvalNodeQuery(hctx, req.Ops, req.Payload)
		if qerr != nil {
			return rnet.QueryResponse{Err: qerr.Error()}
		}
		return rnet.QueryResponse{Payload: payload}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	clientSess, _, _ := newTestSession(t)
	clientSess.RegisterNode("w1", ln.Addr().String(), clientTLS, lease)

	in := table.New()
	in.AddCol("name", table.ColStr)
	in.AddColWithUnit("size", table.ColI64, table.UnitBytes)
	in.Cols[0].PushString("small")
	in.Cols[1].PushI64(50)
	in.Cols[0].PushString("large")
	in.Cols[1].PushI64(250)
	clientSess.mu.Lock()
	clientSess.tableVars["src"] = in
	clientSess.mu.Unlock()

	gotTbl, code, err := clientSess.EvalString(ctx, `$src | @w1 where size > 100 | select name size`)
	if err != nil || code != 0 {
		t.Fatalf("remote @w1 query failed: code=%d err=%v", code, err)
	}
	if gotTbl.RowCount() != 1 || gotTbl.Cols[0].StrAt(0) != "large" {
		t.Fatalf("unexpected remote result: rows=%d", gotTbl.RowCount())
	}

	clientSess.SetHistory([]repl.HistoryEntry{{Command: "ls", Timestamp: time.Now()}})
	if len(clientSess.History()) != 1 {
		t.Fatalf("expected 1 history entry")
	}
	if len(clientSess.Complete("wh", 2)) == 0 {
		t.Fatalf("expected completion candidates for 'wh'")
	}
}

func TestMultilinePipeAndContinuations(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	s, out, _ := newTestSession(t)
	ctx := context.Background()

	tbl, code, err := s.EvalString(ctx, fmt.Sprintf("ls %q |\ntake 2", dir))
	if err != nil || code != 0 {
		t.Fatalf("multiline pipe failed: code=%d err=%v", code, err)
	}
	if tbl.RowCount() != 2 {
		t.Fatalf("expected 2 rows from multiline ls | take 2, got %d", tbl.RowCount())
	}

	out.Reset()
	res := s.Exec(ctx, "true &&\necho and-ok")
	if res.Err != nil || res.ExitCode != 0 || strings.TrimSpace(out.String()) != "and-ok" {
		t.Fatalf("multiline && failed: code=%d err=%v out=%q", res.ExitCode, res.Err, out.String())
	}

	out.Reset()
	res = s.Exec(ctx, "false ||\necho or-ok")
	if res.Err != nil || res.ExitCode != 0 || strings.TrimSpace(out.String()) != "or-ok" {
		t.Fatalf("multiline || failed: code=%d err=%v out=%q", res.ExitCode, res.Err, out.String())
	}

	out.Reset()
	res = s.Exec(ctx, "echo hello \\\nworld")
	if res.Err != nil || res.ExitCode != 0 || strings.TrimSpace(out.String()) != "hello world" {
		t.Fatalf("backslash continuation failed: code=%d err=%v out=%q", res.ExitCode, res.Err, out.String())
	}
}

func TestAggInt64Precision(t *testing.T) {
	const v1 int64 = (1 << 54) + 1
	const v2 int64 = (1 << 54) + 3
	tbl := table.New()
	c := tbl.AddCol("val", table.ColI64)
	c.PushI64(v1)
	c.PushI64(v2)

	out, err := opAgg(tbl, "s=sum(val), lo=min(val), hi=max(val)")
	if err != nil {
		t.Fatalf("opAgg failed: %v", err)
	}
	if got := out.Cols[out.FindCol("s")].I64[0]; got != v1+v2 {
		t.Fatalf("sum precision lost: got %d, want %d", got, v1+v2)
	}
	if got := out.Cols[out.FindCol("lo")].I64[0]; got != v1 {
		t.Fatalf("min precision lost: got %d, want %d", got, v1)
	}
	if got := out.Cols[out.FindCol("hi")].I64[0]; got != v2 {
		t.Fatalf("max precision lost: got %d, want %d", got, v2)
	}
}

func TestCSVFastPathAndQuotedFallback(t *testing.T) {
	plain := "id,name,score,ok\n1,alice,9.5,true\n2,bob,,false\n"
	tbl, err := formats.ParseDelimited(strings.NewReader(plain), ',')
	if err != nil {
		t.Fatalf("plain CSV failed: %v", err)
	}
	if tbl.RowCount() != 2 || len(tbl.Cols) != 4 {
		t.Fatalf("unexpected plain CSV shape: %d rows x %d cols", tbl.RowCount(), len(tbl.Cols))
	}
	if tbl.Cols[0].Type != table.ColI64 || tbl.Cols[0].I64[1] != 2 {
		t.Fatalf("unexpected id col: type=%v val=%v", tbl.Cols[0].Type, tbl.Cols[0].I64)
	}
	if !tbl.Cols[2].IsNull(1) {
		t.Fatalf("expected NULL score on row 1")
	}
	if tbl.Cols[3].Type != table.ColBool || !tbl.Cols[3].Bool[0] || tbl.Cols[3].Bool[1] {
		t.Fatalf("unexpected bool col: type=%v vals=%v", tbl.Cols[3].Type, tbl.Cols[3].Bool)
	}

	quoted := "id,note\n1,\"hello, world\"\n2,\"line1\nline2\"\n"
	qtbl, err := formats.ParseDelimited(strings.NewReader(quoted), ',')
	if err != nil {
		t.Fatalf("quoted CSV failed: %v", err)
	}
	if qtbl.RowCount() != 2 {
		t.Fatalf("expected 2 quoted rows, got %d", qtbl.RowCount())
	}
	if got := qtbl.Cols[1].StrAt(0); got != "hello, world" {
		t.Fatalf("expected 'hello, world', got %q", got)
	}
	if got := qtbl.Cols[1].StrAt(1); got != "line1\nline2" {
		t.Fatalf("expected 'line1\\nline2', got %q", got)
	}
}
