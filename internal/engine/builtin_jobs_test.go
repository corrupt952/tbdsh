package engine

import "testing"

func TestJobBuiltins_WithoutJobs_ReportStatus(t *testing.T) {
	for line, fails := range map[string]bool{"jobs": false, "wait": false, "fg": true, "bg": true, "disown": true} {
		run := runLine(t.TempDir(), line)
		if (run.code != 0) != fails {
			t.Errorf("%s: code=%d message=%q", line, run.code, run.message())
		}
	}
}
