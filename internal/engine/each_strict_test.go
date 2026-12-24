package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestEach_RowStandardError_ReachesShellInRowOrder(t *testing.T) {
	for _, workers := range []string{"", "-p 8"} {
		dir := t.TempDir()
		writeFixture(t, dir, "n.csv", threeRows)
		var stdout, stderr bytes.Buffer
		newLineSession(dir, &stdout, &stderr).Exec(context.Background(), "open n.csv | each "+workers+" nosuchcommand$row.x")
		got := stderr.String()
		one, two, three := strings.Index(got, "nosuchcommand1"), strings.Index(got, "nosuchcommand2"), strings.Index(got, "nosuchcommand3")
		if one < 0 || two < one || three < two {
			t.Errorf("each %s: stderr = %q", workers, got)
		}
	}
}

func TestEach_UnknownRowReference_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for _, query := range []string{"open n.csv | each echo $row.nosuch", "open n.csv | each { echo $it.nosuch }"} {
		assertQueryFails(t, s, query, `each: unknown column "nosuch"`)
	}
}
