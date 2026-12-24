package engine

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/corrupt952/tbdsh/internal/table"
)

func TestRowValues_NonFiniteNumber_EncodesAsJSONNull(t *testing.T) {
	tbl := table.New()
	col := tbl.AddCol("v", table.ColF64)
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1.5} {
		col.PushF64(v)
	}
	for row, want := range []string{`{"v":null}`, `{"v":null}`, `{"v":null}`, `{"v":1.5}`} {
		encoded, err := json.Marshal(rowValues(tbl, row))
		if err != nil || string(encoded) != want {
			t.Errorf("row %d: %s err=%v, want %s", row, encoded, err, want)
		}
	}
}
