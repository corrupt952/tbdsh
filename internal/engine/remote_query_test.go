package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	rnet "github.com/corrupt952/tbdsh/internal/net"
	"github.com/corrupt952/tbdsh/internal/table"
)

type recordingNode struct {
	client   *Session
	received *[]string
}

func startRecordingNode(t *testing.T) recordingNode {
	t.Helper()
	dir := t.TempDir()
	caDir := filepath.Join(dir, "ca")
	if err := rnet.InitCA(caDir); err != nil {
		t.Fatal(err)
	}
	if err := rnet.IssueCert(caDir, "worker", "server", "127.0.0.1", dir); err != nil {
		t.Fatal(err)
	}
	if err := rnet.IssueCert(caDir, "client", "client", "", dir); err != nil {
		t.Fatal(err)
	}
	lease, err := rnet.IssueLease(caDir, "test", "w1", []string{"*"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	files := func(name string) rnet.TLSConfig {
		return rnet.TLSConfig{
			CACertPath: filepath.Join(caDir, "ca.crt"),
			CertPath:   filepath.Join(dir, name+".crt"),
			KeyPath:    filepath.Join(dir, name+".key"),
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	worker, _, _ := newTestSession(t)
	received := &[]string{}
	listener, err := rnet.StartWorker(ctx, "127.0.0.1:0", "w1", files("worker"), true, func(ctx context.Context, req rnet.QueryRequest) rnet.QueryResponse {
		*received = req.Ops
		payload, _, err := worker.EvalNodeQuery(ctx, req.Ops, req.Payload)
		if err != nil {
			return rnet.QueryResponse{Err: err.Error()}
		}
		return rnet.QueryResponse{Payload: payload}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	client, _, _ := newTestSession(t)
	client.RegisterNode("w1", listener.Addr().String(), files("client"), lease)
	client.tableVars["src"] = oneRowTable()
	return recordingNode{client: client, received: received}
}

func oneRowTable() *table.Table {
	tbl := table.New()
	tbl.AddCol("v", table.ColI64).PushI64(1)
	return tbl
}

func TestRemoteQuery_ReadOnlyScope_IsBlocked(t *testing.T) {
	node := startRecordingNode(t)
	target := filepath.Join(t.TempDir(), "remote.csv")
	res := node.client.Exec(context.Background(), `sandbox --ro { $src | @w1 write "`+target+`" }`)
	if _, err := os.Stat(target); err == nil {
		t.Errorf("the remote node wrote %s for a read-only scope", target)
	}
	if res.Err == nil || !strings.Contains(res.Err.Error(), "read-only") || len(*node.received) != 0 {
		t.Errorf("err=%v received=%q", res.Err, *node.received)
	}
}

func TestRemoteQuery_Pipeline_SendsOneCommandPerOp(t *testing.T) {
	node := startRecordingNode(t)
	cases := []struct {
		script string
		want   []string
	}{
		{`$src | @w1 where (v > 0 && v < 2)`, []string{`where (v > 0 && v < 2)`}},
		{`@w1 echo "a|b" | lines | where line contains "a|b"`, []string{`echo "a|b"`, `lines`, `where line contains "a|b"`}},
	}
	for _, tc := range cases {
		if res := node.client.Exec(context.Background(), tc.script); res.Err != nil {
			t.Errorf("%q: %v", tc.script, res.Err)
		}
		if !reflect.DeepEqual(*node.received, tc.want) {
			t.Errorf("%q: sent %q, want %q", tc.script, *node.received, tc.want)
		}
	}
}

func TestEvalNodeQuery_OpWithSeveralCommands_RunsNothing(t *testing.T) {
	s, _, _ := newTestSession(t)
	target := filepath.Join(t.TempDir(), "leak.txt")
	for _, op := range []string{
		`echo a ; echo b > ` + target,
		`echo a > ` + target + ` ; echo b`,
		`echo a | tee ` + target,
		`echo a && echo b > ` + target,
		`false || echo b > ` + target,
		`echo a > ` + target + ` &`,
	} {
		if _, _, err := s.EvalNodeQuery(context.Background(), []string{op}, oneRowTable().EncodeBinary()); err == nil {
			t.Errorf("%q: expected an error", op)
		}
		if _, err := os.Stat(target); err == nil {
			t.Fatalf("%q ran and wrote %s", op, target)
		}
	}
}

func TestEvalNodeQuery_OperatorsInsideExpression_Run(t *testing.T) {
	s, _, _ := newTestSession(t)
	payload, code, err := s.EvalNodeQuery(context.Background(), []string{"where (v > 0 && v < 2)", "derive w = v + 1"}, oneRowTable().EncodeBinary())
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	got, err := table.DecodeBinary(payload)
	if err != nil || got.RowCount() != 1 || got.FindCol("w") < 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
