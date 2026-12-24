package engine

import (
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestColumnFromValues_MixedKinds_ChoosesWidestType(t *testing.T) {
	bytesVal := i64UnitVal(3, table.UnitBytes)
	cases := []struct {
		name string
		vals []value
		typ  table.ColType
		unit table.DisplayUnit
	}{
		{"int", []value{nullVal(), bytesVal}, table.ColI64, table.UnitBytes},
		{"int and float", []value{bytesVal, f64Val(1.5)}, table.ColF64, table.UnitBytes},
		{"bool and int", []value{boolVal(true), i64Val(2)}, table.ColI64, table.UnitNone},
		{"bool", []value{boolVal(true), nullVal()}, table.ColBool, table.UnitNone},
		{"text and int", []value{strVal("a"), bytesVal}, table.ColStr, table.UnitNone},
		{"only null", []value{nullVal()}, table.ColStr, table.UnitNone},
		{"empty", nil, table.ColStr, table.UnitNone},
	}
	for _, tc := range cases {
		col := columnFromValues("x", tc.vals, nil)
		if col.Name != "x" || col.Type != tc.typ || col.Unit != tc.unit || col.Len() != len(tc.vals) {
			t.Errorf("%s: got %s/%s/%s with %d rows, want x/%s/%s with %d rows", tc.name, col.Name, col.Type, col.Unit, col.Len(), tc.typ, tc.unit, len(tc.vals))
		}
		for r, v := range tc.vals {
			if col.IsNull(r) != (v.kind == vkNull) {
				t.Errorf("%s: row %d null = %v", tc.name, r, col.IsNull(r))
			}
		}
	}
}

func TestColumnFromValues_ReplacedColumn_KeepsTypeAndUnit(t *testing.T) {
	replaced := &table.Column{Name: "size", Type: table.ColI64, Unit: table.UnitBytes}
	if col := columnFromValues("size", []value{nullVal()}, replaced); col.Type != table.ColI64 || col.Unit != table.UnitBytes {
		t.Errorf("only null: got %s/%s", col.Type, col.Unit)
	}
	if col := columnFromValues("size", []value{f64Val(2)}, replaced); col.Type != table.ColF64 || col.Unit != table.UnitBytes {
		t.Errorf("float without unit: got %s/%s", col.Type, col.Unit)
	}
	if col := columnFromValues("size", []value{strVal("x")}, replaced); col.Type != table.ColStr || col.Unit != table.UnitNone {
		t.Errorf("text: got %s/%s", col.Type, col.Unit)
	}
}
