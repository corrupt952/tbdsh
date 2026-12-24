package sys

import "testing"

func TestDecodeProcNetAddrAndState(t *testing.T) {
	addr, port, ok := decodeProcNetAddr("0100007F:1F90", false)
	if !ok || addr != "127.0.0.1" || port != 8080 {
		t.Fatalf("IPv4 decode mismatch: addr=%q port=%d ok=%v", addr, port, ok)
	}

	addr6, port6, ok := decodeProcNetAddr("00000000000000000000000001000000:0050", true)
	if !ok || addr6 != "::1" || port6 != 80 {
		t.Fatalf("IPv6 decode mismatch: addr=%q port=%d ok=%v", addr6, port6, ok)
	}

	if got := tcpStateName("0A"); got != "LISTEN" {
		t.Fatalf("expected LISTEN, got %q", got)
	}
	if got := tcpStateName("01"); got != "ESTABLISHED" {
		t.Fatalf("expected ESTABLISHED, got %q", got)
	}
	if got := tcpStateName("06"); got != "TIME_WAIT" {
		t.Fatalf("expected TIME_WAIT, got %q", got)
	}
}
