package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/corrupt952/tbdsh/internal/engine"
	rnet "github.com/corrupt952/tbdsh/internal/net"
)

func (o workerOptions) isComplete() bool {
	for _, value := range []string{o.listen, o.node, o.caPath, o.certPath, o.keyPath} {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

func runWorker(o workerOptions, stdout, stderr io.Writer) int {
	if !o.isComplete() {
		fmt.Fprintln(stderr, "tbdsh --worker: --listen, --node, --ca, --cert, and --key are required")
		return 2
	}

	session := engine.NewSession(engine.Options{
		Stdin:  strings.NewReader(""),
		Stdout: stdout,
		Stderr: stderr,
	})
	defer session.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tlsConfig := rnet.TLSConfig{CACertPath: o.caPath, CertPath: o.certPath, KeyPath: o.keyPath}
	listener, err := rnet.StartWorker(ctx, o.listen, o.node, tlsConfig, o.requireLease, answerQueries(session))
	if err != nil {
		fmt.Fprintf(stderr, "tbdsh --worker: %v\n", err)
		return 1
	}
	fmt.Fprintf(stderr, "tbdsh worker %q listening on %s\n", o.node, listener.Addr().String())
	<-ctx.Done()
	return 0
}

func answerQueries(session *engine.Session) func(context.Context, rnet.QueryRequest) rnet.QueryResponse {
	return func(ctx context.Context, req rnet.QueryRequest) rnet.QueryResponse {
		payload, code, err := session.EvalNodeQuery(ctx, req.Ops, req.Payload)
		resp := rnet.QueryResponse{Payload: payload}
		if err != nil {
			resp.Err = err.Error()
		} else if code != 0 {
			resp.Err = fmt.Sprintf("exit code %d", code)
		}
		return resp
	}
}
