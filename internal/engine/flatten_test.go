package engine

import "testing"

const listRows = `{"id":1,"tags":["x","y"]}
{"id":2,"tags":[]}
{"id":3,"tags":null}
{"id":4,"tags":[null,{"q":1}]}
`

func TestFlatten_EmptyAndNullArrays_DroppedUnlessKept(t *testing.T) {
	s := operatorSession(t, map[string]string{"l.ndjson": listRows})
	for _, command := range []string{"flatten tags", "unnest tags", "flatten"} {
		query := "open l.ndjson | " + command
		assertColumn(t, s, query, "id", "1", "1", "4", "4")
		assertColumn(t, s, query, "tags", "x", "y", "null", `{"q":1}`)
	}
	assertColumn(t, s, "open l.ndjson | flatten tags --keep-empty", "id", "1", "1", "2", "3", "4", "4")
	assertColumn(t, s, "open l.ndjson | unnest --keep-empty tags", "tags", "x", "y", "null", "null", "null", `{"q":1}`)
}

func TestFlatten_NonTextColumn_DropsNullRows(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": "x,y\n1,a\n,b\n3,c\n"})
	assertColumn(t, s, "open n.csv | flatten x", "y", "a", "c")
	assertColumn(t, s, "open n.csv | flatten x --keep-empty", "y", "a", "b", "c")
}

func TestFlatten_NoListColumn_ReturnsInput(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertColumn(t, s, "open n.csv | flatten", "x", "1", "2", "3")
}

func TestFlatten_BadArguments_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	assertQueryFails(t, s, "open n.csv | flatten nosuch", `unknown column "nosuch"`)
	assertQueryFails(t, s, "open n.csv | unnest", "unnest: usage")
}
