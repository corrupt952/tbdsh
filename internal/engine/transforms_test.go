package engine

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

func (s *Session) callBuiltin(ctx context.Context, name string, args []string, input *table.Table, stdin io.Reader, stdout, stderr io.Writer) (*table.Table, int, bool, error) {
	tbl, code, _, err := s.execBuiltin(ctx, name, args, input, stdin, stdout, stderr)
	return tbl, code, s.isBuiltin(name), err
}

func TestUpdate_SeveralAssignments_KeepsColumnOrderAndUnit(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	tbl.AddCol("name", table.ColStr)
	tbl.AddColWithUnit("size", table.ColI64, table.UnitBytes)
	tbl.AddCol("price", table.ColI64)
	tbl.Cols[0].PushString("alpha")
	tbl.Cols[0].PushString("beta")
	tbl.Cols[1].PushI64(100)
	tbl.Cols[1].PushI64(250)
	tbl.Cols[2].PushI64(10)
	tbl.Cols[2].PushI64(20)

	out, code, handled, err := s.callBuiltin(context.Background(), "update", []string{"size = size * 2, price = price + 5, total = size + price"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || code != 0 {
		t.Fatalf("update failed: handled=%v code=%d err=%v", handled, code, err)
	}
	if len(out.Cols) != 4 {
		t.Fatalf("expected 4 cols, got %d", len(out.Cols))
	}
	wantOrder := []string{"name", "size", "price", "total"}
	for i, w := range wantOrder {
		if out.Cols[i].Name != w {
			t.Fatalf("col %d: want %q got %q", i, w, out.Cols[i].Name)
		}
	}
	if out.Cols[1].Unit != table.UnitBytes {
		t.Fatalf("expected UnitBytes preserved on size, got %v", out.Cols[1].Unit)
	}
	if out.Cols[1].I64[0] != 200 || out.Cols[1].I64[1] != 500 {
		t.Fatalf("unexpected size values: %v", out.Cols[1].I64)
	}
	if out.Cols[2].I64[0] != 15 || out.Cols[2].I64[1] != 25 {
		t.Fatalf("unexpected price values: %v", out.Cols[2].I64)
	}
	if out.Cols[3].I64[0] != 215 || out.Cols[3].I64[1] != 525 {
		t.Fatalf("unexpected total values: %v", out.Cols[3].I64)
	}
}

func TestEach_SequentialAndParallel_KeepRowOrder(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	tbl.AddCol("service", table.ColStr)
	tbl.AddCol("port", table.ColI64)
	for i, svc := range []string{"api", "auth", "web", "worker"} {
		tbl.Cols[0].PushString(svc)
		tbl.Cols[1].PushI64(int64(8000 + i))
	}

	out, code, handled, err := s.callBuiltin(context.Background(), "each", []string{"echo $row_index:$row.service:$it.port"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || code != 0 {
		t.Fatalf("each seq failed: handled=%v code=%d err=%v", handled, code, err)
	}
	if out.RowCount() != 4 || len(out.Cols) != 3 {
		t.Fatalf("unexpected shape: rows=%d cols=%d", out.RowCount(), len(out.Cols))
	}
	want := []string{"0:api:8000", "1:auth:8001", "2:web:8002", "3:worker:8003"}
	for i, w := range want {
		if got := out.Cols[2].StrAt(i); got != w {
			t.Fatalf("row %d: want %q got %q", i, w, got)
		}
	}

	outP, code, handled, err := s.callBuiltin(context.Background(), "each", []string{"--parallel=4", "echo $row_index:$row_service:$row_port"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || code != 0 {
		t.Fatalf("each parallel failed: handled=%v code=%d err=%v", handled, code, err)
	}
	for i, w := range want {
		if got := outP.Cols[2].StrAt(i); got != w {
			t.Fatalf("parallel row %d: want %q got %q", i, w, got)
		}
	}
}

func TestFlattenAndUnnest_ListColumn_ExpandsRows(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	tbl.AddCol("id", table.ColI64)
	tbl.AddCol("tags", table.ColStr)
	tbl.Cols[0].PushI64(1)
	tbl.Cols[1].PushString(`["go","rust"]`)
	tbl.Cols[0].PushI64(2)
	tbl.Cols[1].PushString(`[]`)
	tbl.Cols[0].PushI64(3)
	tbl.Cols[1].PushNull()
	tbl.Cols[0].PushI64(4)
	tbl.Cols[1].PushString("alpha\nbeta")

	out, _, handled, err := s.callBuiltin(context.Background(), "flatten", nil, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil {
		t.Fatalf("flatten failed: %v", err)
	}
	if out.RowCount() != 4 {
		t.Fatalf("expected 4 rows, got %d", out.RowCount())
	}
	if out.Cols[1].StrAt(0) != "go" || out.Cols[1].StrAt(1) != "rust" || out.Cols[1].StrAt(2) != "alpha" || out.Cols[1].StrAt(3) != "beta" {
		t.Fatalf("unexpected flattened values")
	}

	outK, _, handled, err := s.callBuiltin(context.Background(), "unnest", []string{"tags", "--keep-empty"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil {
		t.Fatalf("unnest --keep-empty failed: %v", err)
	}
	if outK.RowCount() != 6 {
		t.Fatalf("expected 6 rows with --keep-empty, got %d", outK.RowCount())
	}
	if !outK.Cols[1].IsNull(2) || !outK.Cols[1].IsNull(3) {
		t.Fatalf("expected rows 2 and 3 to be NULL")
	}
}

func TestTranspose_HeaderRow_NamesColumns(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	tbl.AddCol("metric", table.ColStr)
	tbl.AddCol("a", table.ColI64)
	tbl.AddCol("b", table.ColI64)
	tbl.Cols[0].PushString("q1")
	tbl.Cols[1].PushI64(10)
	tbl.Cols[2].PushI64(20)
	tbl.Cols[0].PushString("q2")
	tbl.Cols[1].PushI64(30)
	tbl.Cols[2].PushI64(40)

	out, _, _, err := s.callBuiltin(context.Background(), "transpose", nil, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("transpose failed: %v", err)
	}
	if out.RowCount() != 3 || len(out.Cols) != 3 {
		t.Fatalf("expected 3x3 transposed table, got %dx%d", out.RowCount(), len(out.Cols))
	}
	if out.Cols[0].StrAt(1) != "a" || out.Cols[1].StrAt(1) != "10" || out.Cols[2].StrAt(1) != "30" {
		t.Fatalf("unexpected transposed values")
	}

	outH, _, _, err := s.callBuiltin(context.Background(), "transpose", []string{"--header-row"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("transpose --header-row failed: %v", err)
	}
	if outH.RowCount() != 2 || len(outH.Cols) != 3 {
		t.Fatalf("expected 2x3 transposed table, got %dx%d", outH.RowCount(), len(outH.Cols))
	}
	if outH.Cols[1].Name != "q1" || outH.Cols[2].Name != "q2" {
		t.Fatalf("expected headers q1, q2; got %q, %q", outH.Cols[1].Name, outH.Cols[2].Name)
	}
	if outH.Cols[1].StrAt(0) != "10" || outH.Cols[2].StrAt(1) != "40" {
		t.Fatalf("unexpected header-row transposed values")
	}
}

func TestGet_NestedFormats_FindsPath(t *testing.T) {
	s := NewSession(Options{})

	jsonDoc := []byte(`{
  "a": {
    "b": {
      "c": 42
    }
  },
  "items": [{"name": "first"}, {"name": "second"}]
}`)
	jt, err := formats.ParseJSONTable(jsonDoc)
	if err != nil {
		t.Fatalf("parseJSONTable single object failed: %v", err)
	}
	got, _, _, err := s.callBuiltin(context.Background(), "get", []string{"a.b.c"}, jt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || got.RowCount() != 1 || got.Cols[0].I64[0] != 42 {
		t.Fatalf("json get a.b.c failed: err=%v tbl=%+v", err, got)
	}
	gotIdx, _, _, err := s.callBuiltin(context.Background(), "get", []string{"0.items.1.name"}, jt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || gotIdx.RowCount() != 1 || gotIdx.Cols[0].StrAt(0) != "second" {
		t.Fatalf("json get 0.items.1.name failed: err=%v tbl=%+v", err, gotIdx)
	}

	tomlDoc := `
[server.tls]
port = 8443
enabled = true

[database]
ports = [8001, 8002, 8003]
`
	tt, code, handled, err := s.callBuiltin(context.Background(), "from-toml", []string{"--nested"}, nil, strings.NewReader(tomlDoc), &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || code != 0 {
		t.Fatalf("from-toml --nested failed: handled=%v code=%d err=%v", handled, code, err)
	}
	portTbl, _, _, err := s.callBuiltin(context.Background(), "get", []string{"database.ports.0"}, tt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || portTbl.RowCount() != 1 || portTbl.Cols[0].I64[0] != 8001 {
		t.Fatalf("toml get database.ports.0 failed: err=%v tbl=%+v", err, portTbl)
	}
	tlsPort, _, _, err := s.callBuiltin(context.Background(), "get", []string{"server.tls.port"}, tt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || tlsPort.RowCount() != 1 || tlsPort.Cols[0].I64[0] != 8443 {
		t.Fatalf("toml get server.tls.port failed: err=%v tbl=%+v", err, tlsPort)
	}

	yamlDoc := `
server:
  tls:
    port: 9443
    enabled: true
database:
  ports:
    - 5432
    - 5433
`
	yt, code, handled, err := s.callBuiltin(context.Background(), "from-yaml", []string{"--nested"}, nil, strings.NewReader(yamlDoc), &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || code != 0 {
		t.Fatalf("from-yaml --nested failed: handled=%v code=%d err=%v", handled, code, err)
	}
	yPort, _, _, err := s.callBuiltin(context.Background(), "get", []string{"server.tls.port"}, yt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || yPort.RowCount() != 1 || yPort.Cols[0].I64[0] != 9443 {
		t.Fatalf("yaml get server.tls.port failed: err=%v tbl=%+v", err, yPort)
	}
	yDbPort, _, _, err := s.callBuiltin(context.Background(), "get", []string{"database.ports.1"}, yt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || yDbPort.RowCount() != 1 || yDbPort.Cols[0].I64[0] != 5433 {
		t.Fatalf("yaml get database.ports.1 failed: err=%v tbl=%+v", err, yDbPort)
	}

	ttFlat, err := formats.ParseTOMLTable([]byte(tomlDoc))
	if err != nil {
		t.Fatalf("formats.ParseTOMLTable failed: %v", err)
	}
	flatGet, _, _, err := s.callBuiltin(context.Background(), "get", []string{"server.tls.port"}, ttFlat, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || flatGet.RowCount() != 1 || flatGet.Cols[0].I64[0] != 8443 {
		t.Fatalf("flat toml get server.tls.port failed: err=%v tbl=%+v", err, flatGet)
	}
}

func TestAbbr_AddListAndErase_Work(t *testing.T) {
	s := NewSession(Options{})
	_, _, handled, err := s.callBuiltin(context.Background(), "abbr", []string{"add", "gs", "git", "status"}, nil, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil {
		t.Fatalf("abbr add failed: %v", err)
	}
	exp, ok := s.LookupAbbr("gs")
	if !ok || exp != "git status" {
		t.Fatalf("LookupAbbr(gs): got (%q, %v)", exp, ok)
	}
	lst, _, _, err := s.callBuiltin(context.Background(), "abbr", []string{"list"}, nil, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || lst.RowCount() != 1 {
		t.Fatalf("abbr list failed: err=%v rows=%d", err, lst.RowCount())
	}
	if _, _, _, err := s.callBuiltin(context.Background(), "abbr", []string{"remove", "gs"}, nil, nil, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("abbr remove failed: %v", err)
	}
	if _, ok := s.LookupAbbr("gs"); ok {
		t.Fatalf("expected gs to be removed")
	}
}

func TestFromCSV_EdgeCases_KeepValuesAndTypes(t *testing.T) {
	csvData := "id,name,score,ok\r\n1,alice,9.5,true\r\n2,,10,false\r\n3,charlie\r\n\r\n4,dave,7.25,TRUE\r\n"
	tbl, err := formats.ParseDelimited(strings.NewReader(csvData), ',')
	if err != nil {
		t.Fatalf("parseDelimited unquoted failed: %v", err)
	}
	if tbl.RowCount() != 4 {
		t.Fatalf("expected 4 rows, got %d", tbl.RowCount())
	}
	if tbl.Cols[0].Type != table.ColI64 || tbl.Cols[1].Type != table.ColStr || tbl.Cols[2].Type != table.ColF64 || tbl.Cols[3].Type != table.ColBool {
		t.Fatalf("unexpected col types: %v %v %v %v", tbl.Cols[0].Type, tbl.Cols[1].Type, tbl.Cols[2].Type, tbl.Cols[3].Type)
	}
	if !tbl.Cols[1].IsNull(1) || !tbl.Cols[2].IsNull(2) || !tbl.Cols[3].IsNull(2) {
		t.Fatalf("expected NULLs in row 1 name and row 2 score/ok")
	}

	quoted := "id,note\n1,\"hello, world\"\n2,\"line1\nline2\"\n"
	qt, err := formats.ParseDelimited(strings.NewReader(quoted), ',')
	if err != nil {
		t.Fatalf("parseDelimited quoted failed: %v", err)
	}
	if qt.RowCount() != 2 || qt.Cols[1].StrAt(0) != "hello, world" {
		t.Fatalf("unexpected quoted result: rows=%d val=%q", qt.RowCount(), qt.Cols[1].StrAt(0))
	}

	var buf bytes.Buffer
	buf.WriteString("id,val\n")
	for i := 0; i < 4000; i++ {
		if i == 3500 {
			buf.WriteString("3500,oops_str\n")
		} else {
			buf.WriteString("100,42\n")
		}
	}
	mt, err := formats.ParseDelimited(bytes.NewReader(buf.Bytes()), ',')
	if err != nil {
		t.Fatalf("parseDelimited multi-chunk failed: %v", err)
	}
	if mt.RowCount() != 4000 {
		t.Fatalf("expected 4000 rows, got %d", mt.RowCount())
	}
	if mt.Cols[1].Type != table.ColStr || mt.Cols[1].StrAt(3500) != "oops_str" || mt.Cols[1].StrAt(0) != "42" {
		t.Fatalf("unexpected promoted col: type=%v [0]=%q [3500]=%q", mt.Cols[1].Type, mt.Cols[1].StrAt(0), mt.Cols[1].StrAt(3500))
	}
}

func TestComplete_PipeStage_OffersOperatorsAndColumns(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	c := tbl.AddCol("service", table.ColStr)
	c.PushString("api")
	s.mu.Lock()
	s.lastTable = tbl
	s.mu.Unlock()

	cands := s.Complete("open x.csv | up", len("open x.csv | up"))
	found := false
	for _, cd := range cands {
		if cd.Value == "update" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected update in pipe completions, got %+v", cands)
	}

	colCands := s.Complete("open x.csv | flatten s", len("open x.csv | flatten s"))
	foundCol := false
	for _, cd := range colCands {
		if cd.Value == "service" {
			foundCol = true
		}
	}
	if !foundCol {
		t.Fatalf("expected service column completion after flatten, got %+v", colCands)
	}
}

func TestGet_NonStringConfigTable_DoesNotPanic(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	tbl.AddCol("section", table.ColI64)
	tbl.AddCol("key", table.ColStr)
	tbl.AddCol("value", table.ColI64)
	tbl.Cols[0].PushI64(1)
	tbl.Cols[1].PushString("port")
	tbl.Cols[2].PushI64(8080)

	_, _, handled, err := s.callBuiltin(context.Background(), "get", []string{"section"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil {
		t.Fatalf("get section failed: handled=%v err=%v", handled, err)
	}
	cfg := table.New()
	cfg.AddCol("section", table.ColStr)
	cfg.AddCol("key", table.ColStr)
	cfg.AddCol("value", table.ColStr)
	cfg.Cols[0].PushNull()
	cfg.Cols[1].PushString("k")
	cfg.Cols[2].PushNull()
	cfg.Cols[0].PushString("app")
	cfg.Cols[1].PushString("name")
	cfg.Cols[2].PushNull()
	out, _, handled, err := s.callBuiltin(context.Background(), "get", []string{"app.name"}, cfg, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || out.RowCount() != 1 || !out.Cols[0].IsNull(0) {
		t.Fatalf("get null config value failed: handled=%v err=%v out=%+v", handled, err, out)
	}
}

func TestEach_ReadOnlySandbox_BlocksWrites(t *testing.T) {
	s := NewSession(Options{})
	s.readOnlyDepth = 1
	tbl := table.New()
	tbl.AddCol("name", table.ColStr)
	tbl.Cols[0].PushString("foo")

	_, _, handled, err := s.callBuiltin(context.Background(), "each", []string{"sh -c 'echo hi'"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err == nil || !strings.Contains(err.Error(), "read-only scope") {
		t.Fatalf("expected sandbox --ro error from each, got handled=%v err=%v", handled, err)
	}
}

func TestEach_CellValuesAndPrefixedNames_AreNotReinterpreted(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	tbl.AddCol("name", table.ColStr)
	tbl.AddCol("id", table.ColStr)
	tbl.AddCol("id_name", table.ColStr)

	payload1 := "alice; echo INJECTED"
	payload2 := "bob$(echo INJECTED)"
	tbl.Cols[0].PushString(payload1)
	tbl.Cols[1].PushString("42")
	tbl.Cols[2].PushString("alpha")

	tbl.Cols[0].PushString(payload2)
	tbl.Cols[1].PushString("99")
	tbl.Cols[2].PushString("beta")

	out, code, handled, err := s.callBuiltin(context.Background(), "each", []string{"echo $row.name"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || code != 0 {
		t.Fatalf("each injection test failed: handled=%v code=%d err=%v", handled, code, err)
	}
	if got := out.Cols[2].StrAt(0); got != payload1 {
		t.Fatalf("row 0 expected literal %q, got %q", payload1, got)
	}
	if got := out.Cols[2].StrAt(1); got != payload2 {
		t.Fatalf("row 1 expected literal %q, got %q", payload2, got)
	}

	outP, code, handled, err := s.callBuiltin(context.Background(), "each", []string{"echo $row.id:$row.id_name"}, tbl, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if !handled || err != nil || code != 0 {
		t.Fatalf("each prefix test failed: handled=%v code=%d err=%v", handled, code, err)
	}
	if got := outP.Cols[2].StrAt(0); got != "42:alpha" {
		t.Fatalf("row 0 want 42:alpha, got %q", got)
	}
	if got := outP.Cols[2].StrAt(1); got != "99:beta" {
		t.Fatalf("row 1 want 99:beta, got %q", got)
	}
}

func TestTranspose_DuplicateHeaderValues_AreNumbered(t *testing.T) {
	tbl := table.New()
	tbl.AddCol("k", table.ColStr)
	tbl.AddCol("v", table.ColI64)
	for i, k := range []string{"a", "a", "a_1"} {
		tbl.Cols[0].PushString(k)
		tbl.Cols[1].PushI64(int64(i))
	}
	out, err := opTranspose(tbl, []string{"--header-row"})
	if err != nil {
		t.Fatalf("opTranspose failed: %v", err)
	}
	seen := make(map[string]bool)
	for _, c := range out.Cols {
		if seen[c.Name] {
			t.Fatalf("duplicate header %q in %+v", c.Name, out.Cols)
		}
		seen[c.Name] = true
	}
}

func TestFromTOML_DeepNesting_IsLimited(t *testing.T) {
	s := NewSession(Options{})
	doc := `
matrix = [[1, 2], [3, 4]]
cfg = { a = { x = 1, y = 2 }, b = 3 }
`
	tt, err := formats.ParseTOMLTableNested([]byte(doc))
	if err != nil {
		t.Fatalf("formats.ParseTOMLTableNested failed: %v", err)
	}
	gotM, _, _, err := s.callBuiltin(context.Background(), "get", []string{"matrix.1.0"}, tt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || gotM.RowCount() != 1 || gotM.Cols[0].I64[0] != 3 {
		t.Fatalf("get matrix.1.0 failed: err=%v tbl=%+v", err, gotM)
	}
	gotX, _, _, err := s.callBuiltin(context.Background(), "get", []string{"cfg.a.y"}, tt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || gotX.RowCount() != 1 || gotX.Cols[0].I64[0] != 2 {
		t.Fatalf("get cfg.a.y failed: err=%v tbl=%+v", err, gotX)
	}

	deep := "x = " + strings.Repeat("[", formats.MaxNestedDepth+5) + "1" + strings.Repeat("]", formats.MaxNestedDepth+5) + "\n"
	if _, err := formats.ParseTOMLTableNested([]byte(deep)); err == nil {
		t.Fatalf("expected error for excessively nested TOML value")
	}
}

func TestFromYAML_ListOfMaps_BecomesRows(t *testing.T) {
	s := NewSession(Options{})
	doc := `
services:
  - name: foo
    port: 80
  - name: bar
    port: 443
`
	yt, err := formats.ParseYAMLTableNested([]byte(doc))
	if err != nil {
		t.Fatalf("formats.ParseYAMLTableNested failed: %v", err)
	}
	gotName, _, _, err := s.callBuiltin(context.Background(), "get", []string{"services.0.name"}, yt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || gotName.RowCount() != 1 || gotName.Cols[0].StrAt(0) != "foo" {
		t.Fatalf("get services.0.name failed: err=%v tbl=%+v", err, gotName)
	}
	gotPort, _, _, err := s.callBuiltin(context.Background(), "get", []string{"services.1.port"}, yt, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil || gotPort.RowCount() != 1 || gotPort.Cols[0].I64[0] != 443 {
		t.Fatalf("get services.1.port failed: err=%v tbl=%+v", err, gotPort)
	}
}

func TestEach_RawBlockWithParallelFlag_Runs(t *testing.T) {
	s := NewSession(Options{})
	tbl := table.New()
	tbl.AddCol("service", table.ColStr)
	tbl.AddCol("port", table.ColI64)
	tbl.Cols[0].PushString("api")
	tbl.Cols[1].PushI64(8080)
	tbl.Cols[0].PushString("web")
	tbl.Cols[1].PushI64(3000)

	res := s.opEachRaw(context.Background(), tbl, "--parallel=2 { echo $row.service:$row.port }", io.Discard)
	if res.err != nil {
		t.Fatalf("opEachRaw failed: %v", res.err)
	}
	out := res.table
	if out.RowCount() != 2 {
		t.Fatalf("expected 2 rows, got %d", out.RowCount())
	}
	if got := out.Cols[2].StrAt(0); got != "api:8080" {
		t.Fatalf("row 0 want api:8080, got %q", got)
	}
	if got := out.Cols[2].StrAt(1); got != "web:3000" {
		t.Fatalf("row 1 want web:3000, got %q", got)
	}
}
