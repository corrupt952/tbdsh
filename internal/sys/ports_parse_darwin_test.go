//go:build darwin

package sys

import "testing"

func TestParseLsofLine_Variants_AreDecoded(t *testing.T) {
	cases := []struct {
		line      string
		want      PortInfo
		connected bool
	}{
		{`my\x20app 7 me 3u IPv6 0x1 0t0 TCP [::1]:80 (LISTEN)`,
			PortInfo{Proto: "tcp6", LocalAddr: "::1", LocalPort: 80, RemoteAddr: "*", State: "LISTEN", PID: 7, Process: "my app"}, false},
		{`a\\b 8 me 3u IPv4 0x1 0t0 UDP *:*`,
			PortInfo{Proto: "udp", LocalAddr: "*", RemoteAddr: "*", State: "UNCONN", PID: 8, Process: `a\b`}, false},
		{"srv 9 me 3u IPv4 0x1 0t0 TCP 10.0.0.1:5000->10.0.0.2:443 (ESTABLISHED)",
			PortInfo{Proto: "tcp", LocalAddr: "10.0.0.1", LocalPort: 5000, RemoteAddr: "10.0.0.2", RemotePort: 443, State: "ESTABLISHED", PID: 9, Process: "srv"}, true},
	}
	for _, tc := range cases {
		got, connected, ok := parseLsofLine(tc.line)
		if !ok || got != tc.want || connected != tc.connected {
			t.Errorf("parse(%q) = %+v, %v, %v", tc.line, got, connected, ok)
		}
	}
	for _, line := range []string{"", "short line", "p 1 me 3u IPv4 0x1 0t0 ICMP *:*"} {
		if _, _, ok := parseLsofLine(line); ok {
			t.Errorf("parse(%q) was accepted", line)
		}
	}
}
