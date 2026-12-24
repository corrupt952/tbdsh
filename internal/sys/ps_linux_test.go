package sys

import "testing"

func TestParseLinuxProcStat_NameWithParentheses_KeepsNameAndFields(t *testing.T) {
	stat := "42 (a) b (c)) S 7 42 42 0 -1 0 0 0 0 0 100 100 0 0 20 0 3 0 1000 4096 5\n"
	p, ok := parseLinuxProcStat([]byte(stat), 42, 20, 4096)
	if !ok || p.Command != "a) b (c)" || p.State != "S" || p.PPID != 7 || p.Threads != 3 {
		t.Fatalf("ok=%v command=%q state=%q ppid=%d threads=%d", ok, p.Command, p.State, p.PPID, p.Threads)
	}
	if p.VMSBytes != 4096 || p.RSSBytes != 5*4096 || p.ElapsedNS != 10e9 || p.CPUPct != 20 {
		t.Fatalf("vms=%d rss=%d elapsed=%d cpu=%v", p.VMSBytes, p.RSSBytes, p.ElapsedNS, p.CPUPct)
	}
}

func TestParsePasswdMap(t *testing.T) {
	data := []byte("# comment\nroot:x:0:0:root:/root:/bin/sh\nalice:x:1000:1000:Alice:/home/alice:/bin/bash\n")
	m := parsePasswdMap(data)
	if m[0] != "root" {
		t.Fatalf("expected uid 0 -> root, got %q", m[0])
	}
	if m[1000] != "alice" {
		t.Fatalf("expected uid 1000 -> alice, got %q", m[1000])
	}
}
