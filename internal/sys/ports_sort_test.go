//go:build linux || darwin

package sys

import "testing"

func TestSortPorts_ProtoPortAddress_Order(t *testing.T) {
	ports := []PortInfo{
		{Proto: "udp", LocalPort: 1}, {Proto: "tcp", LocalPort: 90, LocalAddr: "b"},
		{Proto: "tcp", LocalPort: 90, LocalAddr: "a"}, {Proto: "tcp", LocalPort: 8},
	}
	sortPorts(ports)
	want := []PortInfo{
		{Proto: "tcp", LocalPort: 8}, {Proto: "tcp", LocalPort: 90, LocalAddr: "a"},
		{Proto: "tcp", LocalPort: 90, LocalAddr: "b"}, {Proto: "udp", LocalPort: 1},
	}
	for i := range want {
		if ports[i] != want[i] {
			t.Fatalf("ports = %+v", ports)
		}
	}
}
