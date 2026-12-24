package engine

import "testing"

func TestRowOperators_ExtraArgument_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"n.csv": threeRows})
	for query, message := range map[string]string{
		"open n.csv | take 1 2":    "take: expected count",
		"open n.csv | skip 1 2":    "skip: expected count",
		"open n.csv | get x y":     "get: usage",
		"open n.csv | transpose x": "transpose: usage",
		"open n.csv | flatten x y": "flatten: usage",
		"open n.csv | unnest x y":  "unnest: usage",
	} {
		assertQueryFails(t, s, query, message)
	}
}
