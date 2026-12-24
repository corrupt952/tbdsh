package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"

	rnet "github.com/corrupt952/tbdsh/internal/net"
	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

func (s *Session) execRemoteQuery(ctx context.Context, query *syntax.RemoteQuery, input *table.Table) outcome {
	if s.isReadOnly() {
		return failedOutcome(fmt.Errorf("sandbox --ro: remote query '@%s' blocked in read-only scope", query.Node))
	}
	nodes, err := s.remoteNodes(query.Node)
	if err != nil {
		return failedOutcome(err)
	}
	targets := make([]rnet.Target, len(nodes))
	for i, node := range nodes {
		targets[i] = rnet.Target{Addr: node.addr, TLS: node.tlsCfg, Lease: node.lease}
	}
	var payload []byte
	if input != nil {
		payload = input.EncodeBinary()
	}
	responses, err := rnet.FanOutTargets(ctx, targets, query.Ops, payload)
	if err != nil {
		return failedOutcome(err)
	}
	merged, err := mergeResponses(nodes, responses)
	return outcome{table: merged, code: errCode(err), err: err}
}

func (s *Session) remoteNodes(name string) ([]nodeEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name != "all" && name != "*" {
		node, ok := s.nodes[name]
		if !ok {
			return nil, fmt.Errorf("remote query: unknown node %q", name)
		}
		return []nodeEntry{node}, nil
	}
	if len(s.nodes) == 0 {
		return nil, errors.New("remote query: no registered nodes")
	}
	nodes := make([]nodeEntry, 0, len(s.nodes))
	for _, node := range s.nodes {
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].name < nodes[j].name })
	return nodes, nil
}

func mergeResponses(nodes []nodeEntry, responses []rnet.QueryResponse) (*table.Table, error) {
	var merged *table.Table
	for i, response := range responses {
		if response.Err != "" {
			return nil, fmt.Errorf("node %s: %s", nodes[i].name, response.Err)
		}
		if len(response.Payload) == 0 {
			continue
		}
		tbl, err := table.DecodeBinary(response.Payload)
		if err != nil {
			return nil, fmt.Errorf("node %s decode: %w", nodes[i].name, err)
		}
		if merged == nil {
			merged = tbl
		} else if err := merged.AppendTable(tbl); err != nil {
			return nil, fmt.Errorf("node %s merge: %w", nodes[i].name, err)
		}
	}
	if merged == nil {
		merged = table.New()
	}
	return merged, nil
}
