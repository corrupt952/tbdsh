package table

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"reflect"
	"runtime"
	"testing"
)

type wire []byte

func header(cols, rows uint32) wire {
	return append(wire("RLST"), 1).u32(cols).u32(rows)
}

func (w wire) u32(v uint32) wire {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return append(w, b[:]...)
}

func (w wire) col(name string, typ ColType, unit DisplayUnit) wire {
	w = append(w, byte(len(name)), byte(len(name)>>8))
	w = append(w, name...)
	return append(w, byte(typ), byte(unit))
}

func (w wire) raw(b ...byte) wire { return append(w, b...) }

func allKindsTable(rows int) *Table {
	tbl := New()
	for _, typ := range []ColType{ColI64, ColF64, ColStr, ColBool} {
		for _, unit := range []DisplayUnit{UnitNone, UnitBytes, UnitDuration, UnitTimestamp} {
			tbl.AddColWithUnit(typ.String()+"_"+unit.String(), typ, unit)
		}
	}
	for r := 0; r < rows; r++ {
		for i := range tbl.Cols {
			c := &tbl.Cols[i]
			if r%3 == 1 && (r < 8 || i%2 == 0) {
				c.PushNull()
				continue
			}
			switch c.Type {
			case ColI64:
				c.PushI64(int64(r*1000 - 1))
			case ColF64:
				c.PushF64(float64(r) + 0.5)
			case ColStr:
				c.PushString([]string{"", "a", "日本語"}[r%3])
			case ColBool:
				c.PushBool(r%2 == 0)
			}
		}
	}
	return tbl
}

func assertSameTable(t *testing.T, got, want *Table) {
	t.Helper()
	if len(got.Cols) != len(want.Cols) || got.RowCount() != want.RowCount() {
		t.Fatalf("shape = %dx%d, want %dx%d", len(got.Cols), got.RowCount(), len(want.Cols), want.RowCount())
	}
	for i := range want.Cols {
		g, w := &got.Cols[i], &want.Cols[i]
		if g.Name != w.Name || g.Type != w.Type || g.Unit != w.Unit {
			t.Fatalf("col %d schema = %s/%s/%s, want %s/%s/%s", i, g.Name, g.Type, g.Unit, w.Name, w.Type, w.Unit)
		}
	}
	for r := 0; r < want.RowCount(); r++ {
		if !reflect.DeepEqual(got.RowAt(r), want.RowAt(r)) {
			t.Fatalf("row %d = %#v, want %#v", r, got.RowAt(r), want.RowAt(r))
		}
	}
}

func TestEncodeBinary_AllTypesUnitsAndNulls_RoundTrips(t *testing.T) {
	for _, rows := range []int{0, 1, 7, 8, 9, 200, 1000} {
		want := allKindsTable(rows)
		got, err := DecodeBinary(want.EncodeBinary())
		if err != nil {
			t.Fatalf("rows=%d: %v", rows, err)
		}
		assertSameTable(t, got, want)
	}
}

func TestEncodeBinary_NoColumns_RoundTrips(t *testing.T) {
	got, err := DecodeBinary(New().EncodeBinary())
	if err != nil || len(got.Cols) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestEncodeBinary_BitmapShorterThanRows_DecodesWithFullBitmap(t *testing.T) {
	tbl := New()
	c := tbl.AddCol("n", ColI64)
	c.PushNull()
	for i := 0; i < 299; i++ {
		c.PushI64(int64(i))
	}
	got, err := DecodeBinary(tbl.EncodeBinary())
	if err != nil {
		t.Fatal(err)
	}
	if want := (300 + 7) / 8; len(got.Cols[0].Nulls) != want {
		t.Fatalf("bitmap length = %d, want %d", len(got.Cols[0].Nulls), want)
	}
	assertSameTable(t, got, tbl)
}

func TestDecodeBinary_CountBeyondInput_ErrorsWithoutLargeAllocation(t *testing.T) {
	const huge = 1 << 22
	cases := map[string]wire{
		"columns":        header(huge, 0),
		"i64 rows":       header(1, huge).col("a", ColI64, UnitNone).raw(0).u32(huge),
		"f64 rows":       header(1, huge).col("a", ColF64, UnitNone).raw(0).u32(huge),
		"bool rows":      header(1, 1<<31).col("a", ColBool, UnitNone).raw(0).u32(1 << 31),
		"string offsets": header(1, huge).col("a", ColStr, UnitNone).raw(0).u32(huge + 1),
		"string data":    header(1, 0).col("a", ColStr, UnitNone).raw(0).u32(1).u32(0).u32(1 << 31),
		"null bitmap":    header(1, huge).col("a", ColI64, UnitNone).raw(1).u32(1 << 31),
	}
	for name, data := range cases {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := DecodeBinary(data)
		runtime.ReadMemStats(&after)
		if err == nil {
			t.Errorf("%s: expected error", name)
		}
		if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
			t.Errorf("%s: allocated %d bytes for %d bytes of input", name, n, len(data))
		}
	}
}

func TestDecodeBinary_InconsistentTable_Errors(t *testing.T) {
	str := func(rows uint32) wire { return header(1, rows).col("s", ColStr, UnitNone).raw(0) }
	i64 := func(rows uint32) wire { return header(1, rows).col("n", ColI64, UnitNone) }
	cases := map[string]wire{
		"offset not starting at zero": str(1).u32(2).u32(1).u32(2).u32(2).raw('a', 'b'),
		"offsets descending":          str(2).u32(3).u32(0).u32(2).u32(1).u32(2).raw('a', 'b'),
		"data beyond last offset":     str(1).u32(2).u32(0).u32(1).u32(2).raw('a', 'b'),
		"offset beyond data":          str(1).u32(2).u32(0).u32(3).u32(2).raw('a', 'b'),
		"fewer rows than header":      i64(2).raw(0).u32(1).raw(make([]byte, 8)...),
		"more rows than header":       i64(0).raw(0).u32(1).raw(make([]byte, 8)...),
		"second column shorter": header(2, 1).col("a", ColBool, UnitNone).raw(0).u32(1).raw(1).
			col("b", ColBool, UnitNone).raw(0).u32(0),
		"rows without columns":   header(0, 1),
		"bitmap too short":       i64(1).raw(1).u32(0).u32(1).raw(make([]byte, 8)...),
		"bitmap too long":        i64(1).raw(1).u32(2).raw(1, 0).u32(1).raw(make([]byte, 8)...),
		"bitmap bit beyond rows": i64(1).raw(1).u32(1).raw(2).u32(1).raw(make([]byte, 8)...),
		"unknown null flag":      i64(0).raw(2).u32(0).u32(0),
		"unknown unit":           header(1, 0).col("n", ColI64, UnitTimestamp+1).raw(0).u32(0),
		"unknown type":           header(1, 0).col("n", ColBool+1, UnitNone).raw(0).u32(0),
		"trailing bytes":         header(0, 0).raw(0),
	}
	for name, data := range cases {
		if _, err := DecodeBinary(data); err == nil {
			t.Errorf("%s: expected error", name)
		}
		useDecoded(t, data)
	}
}

func useDecoded(t *testing.T, data []byte) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("panic for input %x: %v", data, p)
		}
	}()
	tbl, err := DecodeBinary(data)
	if err != nil {
		return
	}
	rows := tbl.RowCount()
	indices := make([]int, rows)
	for r := 0; r < rows; r++ {
		indices[r] = r
		tbl.RowAt(r)
	}
	for _, format := range []string{"table", "json", "ltsv", "csv", "tsv", "md"} {
		if err := tbl.PrintFormatted(io.Discard, 0, format, false, false); err != nil {
			t.Fatalf("print %s: %v", format, err)
		}
	}
	other := tbl.Materialize(indices)
	if err := other.AppendTable(tbl); err != nil {
		t.Fatalf("append: %v", err)
	}
	for r := 0; r < other.RowCount(); r++ {
		other.RowAt(r)
	}
	again, err := DecodeBinary(tbl.EncodeBinary())
	if err != nil {
		t.Fatalf("re-decode of %x: %v", data, err)
	}
	if !bytes.Equal(again.EncodeBinary(), tbl.EncodeBinary()) {
		t.Fatalf("re-encode differs for %x", data)
	}
}

func fuzzSeeds() [][]byte {
	special := New()
	f := special.AddColWithUnit("f", ColF64, UnitTimestamp)
	f.PushF64(math.NaN())
	f.PushF64(math.Inf(-1))
	return [][]byte{
		New().EncodeBinary(),
		allKindsTable(0).EncodeBinary(),
		allKindsTable(3).EncodeBinary(),
		special.EncodeBinary(),
	}
}

func TestDecodeBinary_EveryByteCorrupted_NeverPanics(t *testing.T) {
	for _, seed := range fuzzSeeds() {
		data := append([]byte(nil), seed...)
		for i := range data {
			orig := data[i]
			values := []byte{0, 1, 2, 3, 4, 0x7f, 0x80, 0xfe, 0xff, orig - 1, orig + 1}
			for bit := 0; bit < 8; bit++ {
				values = append(values, orig^(1<<bit))
			}
			for _, v := range values {
				data[i] = v
				useDecoded(t, data)
			}
			data[i] = orig
			useDecoded(t, data[:i])
		}
	}
}

func FuzzDecodeBinary(f *testing.F) {
	for _, seed := range fuzzSeeds() {
		f.Add(seed)
	}
	f.Fuzz(useDecoded)
}
