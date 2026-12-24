package engine

import "testing"

func TestDecodeJSON_TrailingText_IsRejected(t *testing.T) {
	for _, text := range []string{`{"a":1} trailing`, `[1,2] extra`} {
		if _, ok := decodeJSON(text); ok {
			t.Errorf("%s was accepted", text)
		}
	}
	if _, ok := decodeJSON(`{"a":1}`); !ok {
		t.Errorf("a valid object was rejected")
	}
}
