package net

import (
	"context"
	"crypto/tls"
	"sync"
)

type Target struct {
	Addr  string
	TLS   TLSConfig
	Lease string
}

func FanOutTargets(ctx context.Context, targets []Target, ops []string, payload []byte) ([]QueryResponse, error) {
	if len(targets) == 0 {
		return nil, nil
	}

	results := make([]QueryResponse, len(targets))
	var wg sync.WaitGroup
	wg.Add(len(targets))

	for i, t := range targets {
		go func(idx int, tgt Target) {
			defer wg.Done()
			results[idx] = callNode(ctx, tgt, QueryRequest{Ops: ops, Payload: payload, Lease: tgt.Lease})
		}(i, t)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, nil
}

func callNode(ctx context.Context, tgt Target, req QueryRequest) QueryResponse {
	tc, _, err := buildTLSConfig(tgt.TLS, false)
	if err != nil {
		return QueryResponse{Err: err.Error()}
	}
	dialer := &tls.Dialer{Config: tc}
	conn, err := dialer.DialContext(ctx, "tcp", tgt.Addr)
	if err != nil {
		return QueryResponse{Err: err.Error()}
	}
	defer conn.Close()

	defer closeOnCancel(ctx, conn)()

	if err := writeFrame(conn, req); err != nil {
		return QueryResponse{Err: err.Error()}
	}
	var resp QueryResponse
	if err := readFrame(conn, &resp); err != nil {
		return QueryResponse{Err: err.Error()}
	}
	return resp
}
