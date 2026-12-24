package table

import (
	"bytes"
	"testing"
)

func TestStreamPrinter_BatchesOfOneTable_ShareAHeader(t *testing.T) {
	var out bytes.Buffer
	p := NewStreamPrinter(&out, false, false)
	for _, rows := range [][]string{{"a", "x"}, {"longer", "y"}, {"b", "z"}} {
		tbl := New()
		tbl.AddCol("name", ColStr).PushString(rows[0])
		tbl.AddCol("tag", ColStr).PushString(rows[1])
		if err := p.Print(tbl); err != nil {
			t.Fatal(err)
		}
	}
	const want = "name  tag\n────  ───\na     x  \nlonger  y  \nb       z  \n"
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
	other := New()
	other.AddCol("n", ColI64).PushI64(7)
	out.Reset()
	if err := p.Print(other); err != nil || out.String() != "n\n─\n7\n" {
		t.Errorf("a new set of columns printed %q (%v)", out.String(), err)
	}
}
