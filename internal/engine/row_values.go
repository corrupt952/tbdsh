package engine

import (
	"math"

	"github.com/corrupt952/tbdsh/internal/table"
)

func rowValues(tbl *table.Table, row int) map[string]interface{} {
	values := make(map[string]interface{}, len(tbl.Cols))
	for i, value := range tbl.RowAt(row) {
		values[tbl.Cols[i].Name] = jsonEncodable(value)
	}
	return values
}

func jsonEncodable(value interface{}) interface{} {
	if f, ok := value.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
		return nil
	}
	return value
}
