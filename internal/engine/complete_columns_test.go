package engine

import (
	"reflect"
	"testing"
)

func completedColumns(s *Session, source string) []string {
	line := source + " | select "
	var names []string
	for _, cand := range s.Complete(line, len(line)) {
		names = append(names, cand.Value)
	}
	return names
}

func TestColumnCompletion_OpenedCSVFile_OffersItsHeader(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "items.csv", "name,disk_bytes,files\na,100,2\n")
	line := "open items.csv | where di"
	if got, want := completeAtEnd(completionSession(t, dir), line), []string{"disk_bytes"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestColumnCompletion_FilesystemSource_OffersOnlyProducedColumns(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "a.txt", "x\n")
	s := NewSession(Options{})
	s.cwd = dir
	for _, source := range []string{"du", "ls", "fs", "df"} {
		run := runLine(dir, source)
		if run.err != nil || run.table == nil {
			t.Errorf("%s: err=%v", source, run.err)
			continue
		}
		if got, want := completedColumns(s, source), tableColumnNames(run.table); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: completion offers %q, table has %q", source, got, want)
		}
	}
}

func TestColumnCompletion_ProcessSource_OffersOnlyProducedColumns(t *testing.T) {
	s := NewSession(Options{})
	if got, want := completedColumns(s, "ps"), tableColumnNames(buildPSTable(nil)); !reflect.DeepEqual(got, want) {
		t.Errorf("ps: completion offers %q, table has %q", got, want)
	}
	if got, want := completedColumns(s, "ports"), tableColumnNames(buildPortsTable(nil, false, false)); !reflect.DeepEqual(got, want) {
		t.Errorf("ports: completion offers %q, table has %q", got, want)
	}
}
