package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEachPipeline_FailedRow_ExitsOneAndKeepsTable(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n2\n"})
	res := s.Exec(context.Background(), "open n.csv | each nosuchcommand$row.x")
	if res.ExitCode != 1 || res.Table == nil || res.Table.RowCount() != 2 {
		t.Errorf("exit code = %d, table = %v, want 1 and 2 rows", res.ExitCode, res.Table)
	}
}

func TestEachPipeline_StderrRedirect_ReceivesRowErrors(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x\n1\n"})
	path := filepath.Join(t.TempDir(), "err.txt")
	s.Exec(context.Background(), "open n.csv | each nosuchcommand$row.x 2> "+path)
	got, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(got), "nosuchcommand1") {
		t.Errorf("redirected stderr = %q, err = %v", got, err)
	}
}
