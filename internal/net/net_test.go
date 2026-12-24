package net

import (
	"context"
	"fmt"
	stdnet "net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupTestPKI(t *testing.T) (caDir string, caPEM []byte, serverTLS, clientTLS TLSConfig) {
	t.Helper()
	dir := t.TempDir()
	caDir = filepath.Join(dir, "ca")
	certsDir := filepath.Join(dir, "certs")

	if err := InitCA(caDir); err != nil {
		t.Fatalf("InitCA: %v", err)
	}
	if err := IssueCert(caDir, "worker", "server", "127.0.0.1", certsDir); err != nil {
		t.Fatalf("IssueCert worker: %v", err)
	}
	if err := IssueCert(caDir, "client", "client", "127.0.0.1", certsDir); err != nil {
		t.Fatalf("IssueCert client: %v", err)
	}
	var err error
	caPEM, err = os.ReadFile(filepath.Join(caDir, "ca.crt"))
	if err != nil {
		t.Fatalf("read ca.crt: %v", err)
	}
	serverTLS = TLSConfig{
		CACertPath: filepath.Join(caDir, "ca.crt"),
		CertPath:   filepath.Join(certsDir, "worker.crt"),
		KeyPath:    filepath.Join(certsDir, "worker.key"),
	}
	clientTLS = TLSConfig{
		CACertPath: filepath.Join(caDir, "ca.crt"),
		CertPath:   filepath.Join(certsDir, "client.crt"),
		KeyPath:    filepath.Join(certsDir, "client.key"),
	}
	return caDir, caPEM, serverTLS, clientTLS
}

func TestLeaseIssuanceAndVerification(t *testing.T) {
	caDir, caPEM, _, _ := setupTestPKI(t)

	tok, err := IssueLease(caDir, "alice", "node-1", []string{"select", "where"}, 5*time.Second)
	if err != nil {
		t.Fatalf("IssueLease: %v", err)
	}

	if err := VerifyLease(caPEM, tok, "node-1", []string{"select"}); err != nil {
		t.Fatalf("expected valid lease to pass, got %v", err)
	}

	if err := VerifyLease(caPEM, tok, "node-1", []string{"delete"}); err == nil {
		t.Fatal("expected unauthorized op to be rejected")
	}

	if err := VerifyLease(caPEM, tok, "node-2", []string{"select"}); err == nil {
		t.Fatal("expected wrong node to be rejected")
	}

	tampered := []byte(tok)
	last := len(tampered) - 1
	if tampered[last] == 'A' {
		tampered[last] = 'B'
	} else {
		tampered[last] = 'A'
	}
	if err := VerifyLease(caPEM, string(tampered), "node-1", []string{"select"}); err == nil {
		t.Fatal("expected tampered lease to be rejected")
	}

	shortTok, err := IssueLease(caDir, "alice", "node-1", []string{"select"}, 30*time.Millisecond)
	if err != nil {
		t.Fatalf("IssueLease short: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	if err := VerifyLease(caPEM, shortTok, "node-1", []string{"select"}); err == nil {
		t.Fatal("expected expired lease to be rejected")
	}
}

func TestMTLSHandshakeAndRejections(t *testing.T) {
	caDir, _, serverTLS, clientTLS := setupTestPKI(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ln, err := StartWorker(ctx, "127.0.0.1:0", "node-1", serverTLS, true, func(ctx context.Context, req QueryRequest) QueryResponse {
		return QueryResponse{Payload: []byte("ok:" + string(req.Payload)), Rows: 7}
	})
	if err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	defer ln.Close()
	addr := ln.Addr().String()

	lease, err := IssueLease(caDir, "tester", "node-1", []string{"scan"}, time.Minute)
	if err != nil {
		t.Fatalf("IssueLease: %v", err)
	}

	res, err := FanOutTargets(ctx, []Target{{Addr: addr, TLS: clientTLS, Lease: lease}}, []string{"scan"}, []byte("hello"))
	if err != nil {
		t.Fatalf("FanOutTargets valid: %v", err)
	}
	if res[0].Err != "" || string(res[0].Payload) != "ok:hello" || res[0].Rows != 7 {
		t.Fatalf("unexpected response: %+v", res[0])
	}

	_, _, _, untrustedClientTLS := setupTestPKI(t)
	untrustedRes, _ := FanOutTargets(ctx, []Target{{Addr: addr, TLS: untrustedClientTLS, Lease: lease}}, []string{"scan"}, []byte("nope"))
	if untrustedRes[0].Err == "" {
		t.Fatal("expected untrusted client cert to be rejected")
	}

	rawConn, err := stdnet.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("raw dial: %v", err)
	}
	defer rawConn.Close()
	_ = rawConn.SetDeadline(time.Now().Add(time.Second))
	_, _ = rawConn.Write([]byte("GET / HTTP/1.1\r\n\r\n"))
	buf := make([]byte, 64)
	n, readErr := rawConn.Read(buf)
	if readErr == nil && n > 0 && strings.Contains(string(buf[:n]), "ok:") {
		t.Fatal("worker must not accept plaintext TCP")
	}
}

func TestFanOutParallelAndRemoteCancel(t *testing.T) {
	caDir, _, serverTLS, clientTLS := setupTestPKI(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	targets := make([]Target, 3)
	for i := 0; i < 3; i++ {
		nodeName := fmt.Sprintf("node-%d", i+1)
		id := i + 1
		ln, err := StartWorker(ctx, "127.0.0.1:0", nodeName, serverTLS, false, func(ctx context.Context, req QueryRequest) QueryResponse {
			time.Sleep(40 * time.Millisecond)
			return QueryResponse{
				Payload: []byte(fmt.Sprintf("%s:%s", nodeName, string(req.Payload))),
				Rows:    id * 10,
			}
		})
		if err != nil {
			t.Fatalf("StartWorker %s: %v", nodeName, err)
		}
		defer ln.Close()
		targets[i] = Target{Addr: ln.Addr().String(), TLS: clientTLS}
	}

	start := time.Now()
	res, err := FanOutTargets(ctx, targets, []string{"scan"}, []byte("q"))
	if err != nil {
		t.Fatalf("FanOutTargets 3-node: %v", err)
	}
	elapsed := time.Since(start)
	if len(res) != 3 {
		t.Fatalf("expected 3 responses, got %d", len(res))
	}
	for i, r := range res {
		want := fmt.Sprintf("node-%d:q", i+1)
		if r.Err != "" || string(r.Payload) != want || r.Rows != (i+1)*10 {
			t.Fatalf("res[%d] = %+v, want payload=%q rows=%d", i, r, want, (i+1)*10)
		}
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected parallel fan-out, took %v", elapsed)
	}

	canceledCh := make(chan struct{}, 1)
	slowLn, err := StartWorker(ctx, "127.0.0.1:0", "slow-node", serverTLS, true, func(hctx context.Context, req QueryRequest) QueryResponse {
		select {
		case <-hctx.Done():
			select {
			case canceledCh <- struct{}{}:
			default:
			}
			return QueryResponse{Err: "canceled"}
		case <-time.After(10 * time.Second):
			return QueryResponse{Payload: []byte("should not finish")}
		}
	})
	if err != nil {
		t.Fatalf("StartWorker slow: %v", err)
	}
	defer slowLn.Close()

	lease, err := IssueLease(caDir, "tester", "slow-node", []string{"long"}, time.Minute)
	if err != nil {
		t.Fatalf("IssueLease slow: %v", err)
	}
	timeoutCtx, timeoutCancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer timeoutCancel()

	_, fanErr := FanOutTargets(timeoutCtx, []Target{{Addr: slowLn.Addr().String(), TLS: clientTLS, Lease: lease}}, []string{"long"}, nil)
	if fanErr == nil {
		t.Fatal("expected context deadline exceeded error")
	}

	select {
	case <-canceledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("worker handler ctx was NOT canceled after client timeout")
	}
}
