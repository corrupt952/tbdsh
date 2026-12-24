package engine

import "testing"

func TestJoin_IntegerAndFloatKeys_MatchEqualNumbers(t *testing.T) {
	s := operatorSession(t, map[string]string{
		"left.csv":  "id\n1000000\n2\n3\n",
		"right.csv": "id,w\n1000000.0,a\n2.0,b\n2.5,c\n",
	})
	assertColumn(t, s, "open left.csv | join right.csv on id", "w", "a", "b")
	assertColumn(t, s, "open right.csv | join left.csv on id", "w", "a", "b")
}

func TestJoin_ExtraArgument_Fails(t *testing.T) {
	s := operatorSession(t, map[string]string{"left.csv": threeRows})
	assertQueryFails(t, s, "open left.csv | join left.csv on x extra", "join: usage")
}

const joinLeft = "id,name\n1,a\n2,b\n2,c\n,n\n"

const joinRight = "id,name\n2,x\n2,y\n3,z\n,m\n"

func TestJoin_DuplicateAndNullKeys_MatchSQLite(t *testing.T) {
	s := operatorSession(t, map[string]string{"l.csv": joinLeft, "r.csv": joinRight})
	assertColumn(t, s, "open l.csv | join r.csv on id", "name", "b", "b", "c", "c")
	assertColumn(t, s, "open l.csv | join r.csv on id", "name_right", "x", "y", "x", "y")
	assertColumn(t, s, "open l.csv | join r.csv on id --left", "name", "a", "b", "b", "c", "c", "n")
	assertColumn(t, s, "open l.csv | join r.csv on id -l", "name_right", "null", "x", "y", "x", "y", "null")
}

func TestJoin_DifferentKeyNames_KeepsRightKeyColumn(t *testing.T) {
	s := operatorSession(t, map[string]string{"l.csv": joinLeft, "r.csv": "uid,v\n2,x\n"})
	assertColumn(t, s, "open l.csv | join r.csv on id=uid", "uid", "2", "2")
}

func TestJoin_EmptyRightTable_InnerEmptyLeftNull(t *testing.T) {
	s := operatorSession(t, map[string]string{"l.csv": joinLeft, "e.csv": "id,v\n"})
	assertColumn(t, s, "open l.csv | join e.csv on id", "name")
	assertColumn(t, s, "open l.csv | join e.csv on id --left", "v", "null", "null", "null", "null")
}

func TestJoin_BadArguments_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"l.csv": joinLeft})
	for query, message := range map[string]string{
		"open l.csv | join l.csv":               "join: usage",
		"open l.csv | join l.csv by id":         "join: usage",
		"open l.csv | join l.csv on nosuch":     `left column "nosuch"`,
		"open l.csv | join l.csv on id=nosuch":  `right column "nosuch"`,
		"open l.csv | join missing.csv on id":   `cannot load "missing.csv"`,
		"open l.csv | join l.csv on id --right": "--right",
	} {
		assertQueryFails(t, s, query, message)
	}
}
