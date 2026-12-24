//go:build darwin

package sys

import "testing"

func TestParsePSLine_Columns_AreSplit(t *testing.T) {
	line := "  501     1 me       Ss    12.5   2048 409600 2-03:04:05 /bin/x  two  spaces "
	got, ok := parsePSLine(line)
	want := ProcInfo{PID: 501, PPID: 1, User: "me", State: "Ss", CPUPct: 12.5, RSSBytes: 2048 * 1024,
		VMSBytes: 409600 * 1024, ElapsedNS: (2*86400 + 3*3600 + 4*60 + 5) * 1e9, Args: "/bin/x  two  spaces"}
	if !ok || got != want {
		t.Fatalf("parsed = %+v, %v", got, ok)
	}
	for _, bad := range []string{"", "501 1 me", "PID PPID USER STAT CPU RSS VSZ ELAPSED ARGS"} {
		if _, ok := parsePSLine(bad); ok {
			t.Errorf("parse(%q) was accepted", bad)
		}
	}
}

func TestParsePSDurationNS_Formats_AreSeconds(t *testing.T) {
	cases := map[string]int64{"00:07": 7, "02:00": 120, "01:00:00": 3600, "1-00:00:01": 86401, "9": 9, "1:2:3:4": 0}
	for text, seconds := range cases {
		if got := parsePSDurationNS(text); got != seconds*1e9 {
			t.Errorf("parsePSDurationNS(%q) = %d, want %d s", text, got, seconds)
		}
	}
}
