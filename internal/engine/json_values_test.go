package engine

import "testing"

const wideNumbers = `{"a":[1000000,9007199254740993,1.5],"o":{"n":9007199254740993,"m":1000000}}` + "\n"

func TestFlatten_WideIntegers_KeepEveryDigit(t *testing.T) {
	s := operatorSession(t, map[string]string{"w.ndjson": wideNumbers + `{"a":[],"o":null}` + "\n"})
	assertColumn(t, s, "open w.ndjson | flatten a", "a", "1000000", "9007199254740993", "1.5")
}

func TestGet_WideIntegers_KeepEveryDigit(t *testing.T) {
	s := operatorSession(t, map[string]string{"w.ndjson": wideNumbers + wideNumbers})
	assertColumn(t, s, "open w.ndjson | get o.n", "n", "9007199254740993", "9007199254740993")
	assertColumn(t, s, "open w.ndjson | get o.m", "m", "1000000", "1000000")
}

func TestGet_WideIntegerAmongText_KeepsDigits(t *testing.T) {
	row := `{"a":[1000000,"x",{"k":9007199254740993}]}` + "\n"
	s := operatorSession(t, map[string]string{"w.ndjson": row + `{"a":[]}` + "\n"})
	assertColumn(t, s, "open w.ndjson | get a[]", "value", "1000000", "x", `{"k":9007199254740993}`)
}
