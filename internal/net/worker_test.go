package net

import (
	"context"
	"crypto/tls"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const ioLimit = 30 * time.Second

func startTestWorker(t *testing.T, ctx context.Context, serverTLS TLSConfig, requireLease bool, handler QueryHandler) string {
	t.Helper()
	ln, err := StartWorker(ctx, "127.0.0.1:0", "node-1", serverTLS, requireLease, handler)
	if err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

func echoHandler(_ context.Context, req QueryRequest) QueryResponse {
	return QueryResponse{Payload: req.Payload, Rows: len(req.Ops)}
}

func queryOne(t *testing.T, target Target, ops []string) QueryResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ioLimit)
	defer cancel()
	res, err := FanOutTargets(ctx, []Target{target}, ops, nil)
	if err != nil {
		t.Fatalf("FanOutTargets: %v", err)
	}
	return res[0]
}

func TestStartWorker_ShutdownWithIdleConnection_ClosesIt(t *testing.T) {
	_, _, serverTLS, clientTLS := setupTestPKI(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr := startTestWorker(t, ctx, serverTLS, false, echoHandler)

	config, _, err := buildTLSConfig(clientTLS, false)
	if err != nil {
		t.Fatal(err)
	}
	tickets := ticketSignal{ClientSessionCache: tls.NewLRUClientSessionCache(1), stored: make(chan struct{}, 8)}
	config.ClientSessionCache = tickets
	conn, err := tls.Dial("tcp", addr, config)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte{0, 0}); err != nil {
		t.Fatalf("write: %v", err)
	}
	readErr := make(chan error, 1)
	go func() {
		_, err := conn.Read(make([]byte, 1))
		readErr <- err
	}()
	select {
	case <-tickets.stored:
	case <-time.After(ioLimit):
		t.Fatal("the worker never finished the handshake")
	}

	cancel()
	select {
	case err := <-readErr:
		if err == nil {
			t.Fatal("read after shutdown succeeded, want the connection closed")
		}
	case <-time.After(ioLimit):
		t.Fatal("the worker kept an idle connection open after shutdown")
	}
}

type ticketSignal struct {
	tls.ClientSessionCache
	stored chan struct{}
}

func (s ticketSignal) Put(key string, session *tls.ClientSessionState) {
	s.ClientSessionCache.Put(key, session)
	select {
	case s.stored <- struct{}{}:
	default:
	}
}

func TestStartWorker_ResponseOverFrameLimit_ReportsTheReason(t *testing.T) {
	_, _, serverTLS, clientTLS := setupTestPKI(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr := startTestWorker(t, ctx, serverTLS, false, func(context.Context, QueryRequest) QueryResponse {
		return QueryResponse{Payload: make([]byte, maxFrameSize)}
	})

	res := queryOne(t, Target{Addr: addr, TLS: clientTLS}, []string{"scan"})
	if !strings.Contains(res.Err, "exceeds max") {
		t.Errorf("Err = %q, want the frame size limit", res.Err)
	}
}

func TestStartWorker_LeaseRequired_RunsHandlerOnlyForAValidLease(t *testing.T) {
	caDir, _, serverTLS, clientTLS := setupTestPKI(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ran := make(chan []string, 8)
	addr := startTestWorker(t, ctx, serverTLS, true, func(_ context.Context, req QueryRequest) QueryResponse {
		ran <- req.Ops
		return QueryResponse{Rows: 1}
	})

	otherCA, _, _, _ := setupTestPKI(t)
	issue := func(dir, node string) string {
		token, err := IssueLease(dir, "alice", node, []string{"where"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	for name, lease := range map[string]string{
		"missing":    "",
		"garbage":    "abc",
		"other node": issue(caDir, "node-2"),
		"other CA":   issue(otherCA, "node-1"),
	} {
		res := queryOne(t, Target{Addr: addr, TLS: clientTLS, Lease: lease}, []string{"where a"})
		if !strings.HasPrefix(res.Err, "lease verification failed: ") {
			t.Errorf("%s: Err = %q", name, res.Err)
		}
	}
	if len(ran) != 0 {
		t.Fatalf("handler ran for a rejected lease: %q", <-ran)
	}
	if res := queryOne(t, Target{Addr: addr, TLS: clientTLS, Lease: issue(caDir, "*")}, []string{"where a"}); res.Err != "" || res.Rows != 1 {
		t.Errorf("valid lease: %+v", res)
	}
}

func TestFanOutTargets_UnreachableOrMisconfiguredNode_FailsOnlyThatNode(t *testing.T) {
	_, _, serverTLS, clientTLS := setupTestPKI(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr := startTestWorker(t, ctx, serverTLS, false, echoHandler)
	closed, err := StartWorker(ctx, "127.0.0.1:0", "node-1", serverTLS, false, echoHandler)
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()

	noKey := clientTLS
	noKey.KeyPath = filepath.Join(t.TempDir(), "absent")
	res, err := FanOutTargets(ctx, []Target{
		{Addr: closed.Addr().String(), TLS: clientTLS},
		{Addr: addr, TLS: noKey},
		{Addr: addr, TLS: clientTLS},
	}, []string{"a", "b"}, []byte("p"))
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Err == "" || !strings.Contains(res[1].Err, "load key pair") {
		t.Errorf("errors = %q, %q", res[0].Err, res[1].Err)
	}
	if res[2].Err != "" || string(res[2].Payload) != "p" || res[2].Rows != 2 {
		t.Errorf("reachable node: %+v", res[2])
	}
}

func TestReadFrame_BrokenInput_ReturnsError(t *testing.T) {
	cases := map[string]struct {
		input string
		want  string
	}{
		"empty":        {"", io.EOF.Error()},
		"short header": {"\x00\x00", io.ErrUnexpectedEOF.Error()},
		"short body":   {"\x00\x00\x00\x08{}", io.ErrUnexpectedEOF.Error()},
		"too large":    {"\xff\xff\xff\xff", "exceeds max"},
		"not JSON":     {"\x00\x00\x00\x02xx", "invalid character"},
	}
	for name, tc := range cases {
		var req QueryRequest
		err := readFrame(strings.NewReader(tc.input), &req)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestVerifyLease_MalformedToken_ReturnsError(t *testing.T) {
	caDir, caPEM, _, _ := setupTestPKI(t)
	token, err := IssueLease(caDir, "alice", "node-1", []string{"*"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	payload, signature, _ := strings.Cut(token, ".")
	for _, bad := range []string{"", payload, token + ".x", "!!." + signature, payload + ".!!", payload + ".AAAA", "e30." + signature, token + "="} {
		if err := VerifyLease(caPEM, bad, "node-1", nil); err == nil {
			t.Errorf("VerifyLease(%q) succeeded", bad)
		}
	}
	if err := VerifyLease([]byte("not a certificate"), token, "node-1", nil); err == nil {
		t.Error("VerifyLease with a broken CA succeeded")
	}
	if _, err := IssueLease(caDir, "alice", "node-1", nil, 0); err == nil {
		t.Error("IssueLease with a zero ttl succeeded")
	}
}

func TestInitCA_ExistingLooseKeyFile_IsMadePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not enforced on windows")
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "ca.key")
	if err := os.WriteFile(keyPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitCA(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("key mode = %o, want 600", perm)
	}
}

func TestIssueCert_InvalidRequest_ReturnsError(t *testing.T) {
	caDir, _, _, _ := setupTestPKI(t)
	out := t.TempDir()
	cases := map[string]error{
		"empty name":   IssueCert(caDir, "", "client", "", out),
		"bad address":  IssueCert(caDir, "n", "server", "127.0.0.1,example", out),
		"unknown role": IssueCert(caDir, "n", "clinet", "", out),
		"missing CA":   IssueCert(t.TempDir(), "n", "client", "", out),
	}
	for name, err := range cases {
		if err == nil {
			t.Errorf("%s: succeeded", name)
		}
	}
	if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
		t.Errorf("rejected requests left files: %v %v", entries, err)
	}
}
