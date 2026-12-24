package engine

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestEach_RowReferenceInsideExpression_Filters(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, "open n.csv | each { open n.csv | where x >= $row.x }", "x", "1", "2", "3", "2", "3", "3")
	assertColumn(t, s, "open n.csv | each { open n.csv | where x == $it.x }", "x", "1", "2", "3")
}

func TestEach_ConflictingUnitsAcrossRows_DropsUnit(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	got := evalTable(t, s, "open n.csv | each { open n.csv | derive u = if($row_x == 1, 1KiB, 1h) | take 1 }")
	if unit := got.Cols[1].Unit; unit != table.UnitNone {
		t.Errorf("unit = %q, want none", unit)
	}
}

func TestEach_CommandPerRow_ReportsOutputAndExitCode(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for _, workers := range []string{"", "-p 8", "--parallel=2", "-p 100"} {
		query := "open n.csv | each " + workers + " echo $row_index:$row.x"
		assertColumn(t, s, query, "stdout", "0:1", "1:2", "2:3")
		assertColumn(t, s, query, "exit_code", "0", "0", "0")
	}
	assertColumn(t, s, "open n.csv | each false | select exit_code", "exit_code", "1", "1", "1")
	assertColumn(t, s, "open n.csv | each nosuchcommand | select exit_code", "exit_code", "127", "127", "127")
	assertColumn(t, s, "open n.csv | each { echo $it }", "stdout", `{"x":1}`, `{"x":2}`, `{"x":3}`)
}

func TestEach_NoRows_ReturnsEmptyTable(t *testing.T) {
	s := operatorSession(t, map[string]string{"e.csv": "x\n"})
	assertColumn(t, s, "open e.csv | each echo hi", "stdout")
}

func TestEach_TablesPerRow_AreConcatenated(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, "open n.csv | each { open n.csv | where x == $row.x | derive y = if($row.x == 2, 1.5, x) }", "y", "1", "1.5", "3")
	assertColumn(t, s, `open n.csv | each { open n.csv | take 1 | derive y = if($row.x == 2, "two", x) }`, "y", "1", "two", "1")
	assertColumn(t, s, "open n.csv | each { open n.csv | take 1 | derive y = if($row.x == 2, null, x) }", "y", "1", "null", "1")
}

func TestEach_RowError_FailsWholeStage(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertQueryFails(t, s, "open n.csv | each { open missing.csv }", "missing.csv")
}

func TestEach_CancelledContext_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	input := evalTable(t, s, "open n.csv")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if res := s.opEach(ctx, input, []string{"echo hi"}, io.Discard); !errors.Is(res.err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", res.err)
	}
}

func TestEach_BadArguments_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for query, message := range map[string]string{
		"open n.csv | each":             "missing command",
		"open n.csv | each -p 0 echo":   "--parallel",
		"open n.csv | each -p many ls":  "--parallel",
		"open n.csv | each --nope echo": "--nope",
	} {
		assertQueryFails(t, s, query, message)
	}
}
