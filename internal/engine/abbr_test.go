package engine

import (
	"context"
	"strings"
	"testing"
)

func TestAliasAndAbbr_ListingAfterADefinition_ShowsIt(t *testing.T) {
	s, stdout, _ := newCSVSession(t)
	execAll(t, s, "alias ll='ls -la'", "alias")
	if !strings.Contains(stdout.String(), "ll='ls -la'") {
		t.Fatalf("alias = %q", stdout.String())
	}
	execAll(t, s, "abbr gs='git status'")
	res := s.Exec(context.Background(), "abbr -l")
	if res.ExitCode != 0 || res.Table == nil || res.Table.RowCount() != 1 || res.Table.Cols[0].StrAt(0) != "gs" {
		t.Fatalf("abbr -l: code=%d err=%v tbl=%v", res.ExitCode, res.Err, res.Table)
	}
}

func TestAbbr_EveryWayToChangeIt_PrintsNothing(t *testing.T) {
	for _, line := range []string{"abbr add gs git status", "abbr gs git status", "abbr gs='git status'", "abbr remove gs"} {
		s, stdout, stderr := newCSVSession(t)
		if res := s.Exec(context.Background(), line); res.ExitCode != 0 || res.Table != nil || stdout.Len()+stderr.Len() > 0 {
			t.Errorf("%s: code=%d tbl=%v stdout=%q stderr=%q", line, res.ExitCode, res.Table, stdout, stderr)
		}
	}
}

func TestAbbrAdd_EmptyName_Fails(t *testing.T) {
	s, _, _ := newCSVSession(t)
	if res := s.Exec(context.Background(), `abbr add "" x`); res.ExitCode == 0 {
		t.Fatalf("an empty name was accepted")
	}
}
