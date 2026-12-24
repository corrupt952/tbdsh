package engine

import "testing"

const getRows = `{"id":1,"o":{"a":1,"b":true,"c":1.5,"d":"s"},"l":[{"n":"p"},{"n":"q"}]}
{"id":2,"o":{"a":2,"b":false,"c":2,"d":null},"l":[]}
{"id":3,"o":null,"l":[{"m":1}]}
`

func TestGet_FieldPaths_ReturnOneValuePerRow(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.ndjson": getRows})
	assertColumn(t, s, "open g.ndjson | get o.a", "a", "1", "2", "null")
	assertColumn(t, s, "open g.ndjson | get o.b", "b", "true", "false", "null")
	assertColumn(t, s, "open g.ndjson | get o.c", "c", "1.5", "2", "null")
	assertColumn(t, s, "open g.ndjson | get o.d", "d", "s", "null", "null")
	assertColumn(t, s, "open g.ndjson | get o.nosuch", "nosuch", "null", "null", "null")
	assertColumn(t, s, "open g.ndjson | get l[0].n", "n", "p", "null", "null")
}

func TestGet_Wildcard_CollectsEveryElement(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.ndjson": getRows})
	assertColumn(t, s, "open g.ndjson | get l[].n", "value", "p", "q")
	assertColumn(t, s, "open g.ndjson | get l[*]", "n", "p", "q", "null")
}

func TestGet_RowNumber_SelectsRowAndCell(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.ndjson": getRows})
	assertColumn(t, s, "open g.ndjson | get 1", "id", "2")
	assertColumn(t, s, "open g.ndjson | get 1.id", "id", "2")
	assertColumn(t, s, "open g.ndjson | get 0.l[1].n", "n", "q")
	assertColumn(t, s, "open g.ndjson | get 2.o.a", "a", "null")
}

func TestGet_SingleTextCell_LooksInsideJSON(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.ndjson": `{"body":"{\"k\":[7,8]}","id":1}` + "\n" + `{"body":"x","id":2}` + "\n"})
	assertColumn(t, s, "open g.ndjson | take 1 | get k[1]", "1", "8")
}

func TestGet_BadPaths_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for path, message := range map[string]string{
		"9":       `path "9" not found`,
		"nosuch":  `path "nosuch" not found`,
		"0.no":    `path "0.no" not found`,
		`"x["`:    "unclosed '['",
		`"x[-1]"`: "invalid array index",
		`"x[a]"`:  "invalid array index",
		".":       "empty path",
		`""`:      "get: usage",
	} {
		assertQueryFails(t, s, "open n.csv | get "+path, message)
	}
}
