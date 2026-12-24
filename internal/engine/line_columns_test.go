package engine

import (
	"reflect"
	"testing"
)

const logLines = "k1=v1 3\nbad\n\nk2=v2 4\n"

func TestSplitCol_DelimiterAndNames_SplitLines(t *testing.T) {
	s := operatorSession(t, map[string]string{"p.txt": logLines})
	assertColumn(t, s, "open p.txt | split-col ws", "c0", "k1=v1", "bad", "null", "k2=v2")
	assertColumn(t, s, "open p.txt | split-col = key rest", "key", "k1", "bad", "null", "k2")
	assertColumn(t, s, "open p.txt | split-col = key rest", "rest", "v1 3", "null", "null", "v2 4")
}

func TestParse_CaptureGroups_BecomeColumns(t *testing.T) {
	s := operatorSession(t, map[string]string{"p.txt": logLines})
	got := evalTable(t, s, `open p.txt | parse "(?P<key>\w+)=(\w+)"`)
	if names := columnNames(got); !reflect.DeepEqual(names, []string{"key", "g2"}) {
		t.Errorf("columns = %v", names)
	}
	assertColumn(t, s, `open p.txt | parse "(?P<key>\w+)=(\w+)"`, "g2", "v1", "v2")
}

func TestParseAndSplitCol_BadInput_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"p.txt": logLines, "n.csv": threeRows})
	for query, message := range map[string]string{
		`open p.txt | parse`:        "parse: usage",
		`open p.txt | parse "("`:    "parse: invalid regex",
		`open p.txt | parse abc`:    "at least one capture group",
		`open n.csv | parse "(a)"`:  "no string/line column",
		`open p.txt | split-col`:    "split-col: usage",
		`open n.csv | split-col ws`: "no string/line column",
	} {
		assertQueryFails(t, s, query, message)
	}
}
