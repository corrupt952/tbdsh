package engine

import (
	"testing"

	"github.com/corrupt952/tbdsh/internal/sys"
)

func TestPSTable_UnknownThreadCount_IsNull(t *testing.T) {
	tbl := buildPSTable([]sys.ProcInfo{{PID: 1, Threads: 0}, {PID: 2, Threads: 7}})
	ci := tbl.FindCol("threads")
	if ci < 0 {
		t.Fatal("ps table has no threads column")
	}
	threads := &tbl.Cols[ci]
	if !threads.IsNull(0) {
		t.Errorf("threads of an unknown count = %d, want null", threads.I64[0])
	}
	if threads.IsNull(1) || threads.I64[1] != 7 {
		t.Errorf("threads of a known count = %v, want 7", threads.CellRawString(1))
	}
}
