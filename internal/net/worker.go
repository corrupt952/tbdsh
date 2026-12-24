package net

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	stdnet "net"
)

type QueryHandler func(ctx context.Context, req QueryRequest) QueryResponse

func StartWorker(ctx context.Context, listenAddr, nodeName string, tlsCfg TLSConfig, requireLease bool, handler QueryHandler) (stdnet.Listener, error) {
	if handler == nil {
		return nil, errors.New("query handler is required")
	}
	tc, caPEM, err := buildTLSConfig(tlsCfg, true)
	if err != nil {
		return nil, err
	}
	ln, err := tls.Listen("tcp", listenAddr, tc)
	if err != nil {
		return nil, fmt.Errorf("listen mTLS %s: %w", listenAddr, err)
	}

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				if ctx.Err() != nil || errors.Is(err, stdnet.ErrClosed) {
					return
				}
				continue
			}
			go handleConn(ctx, conn, nodeName, caPEM, requireLease, handler)
		}
	}()

	return ln, nil
}

func handleConn(parentCtx context.Context, conn stdnet.Conn, nodeName string, caPEM []byte, requireLease bool, handler QueryHandler) {
	defer conn.Close()
	defer closeOnCancel(parentCtx, conn)()

	if tc, ok := conn.(*tls.Conn); ok {
		if err := tc.HandshakeContext(parentCtx); err != nil {
			return
		}
	}

	var req QueryRequest
	if err := readFrame(conn, &req); err != nil {
		return
	}

	if requireLease {
		if err := VerifyLease(caPEM, req.Lease, nodeName, req.Ops); err != nil {
			_ = writeFrame(conn, QueryResponse{Err: "lease verification failed: " + err.Error()})
			return
		}
	}

	handlerCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	disconnected := cancelOnDisconnect(conn, cancel)

	resp := handler(handlerCtx, req)
	if handlerCtx.Err() == nil {
		if err := writeFrame(conn, resp); errors.Is(err, errFrameTooLarge) {
			_ = writeFrame(conn, QueryResponse{Err: err.Error()})
		}
	}
	_ = conn.Close()
	<-disconnected
}

func closeOnCancel(ctx context.Context, conn stdnet.Conn) (stop func()) {
	stopped := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stopped:
		}
	}()
	return func() { close(stopped) }
}

func cancelOnDisconnect(conn stdnet.Conn, cancel context.CancelFunc) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		var b [1]byte
		for {
			if _, err := conn.Read(b[:]); err != nil {
				cancel()
				return
			}
		}
	}()
	return done
}
