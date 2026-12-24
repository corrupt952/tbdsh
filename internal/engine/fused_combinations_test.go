package engine

import "testing"

func TestFusedPipeline_LiteralAndMixedConditions_MatchRegularPath(t *testing.T) {
	conditions := []string{
		`v > -3`,
		`v <= -1`,
		`f > -0.0`,
		`f == 0.0`,
		`v > 1h`,
		`v < 2.5 and f >= 1`,
		`v startswith "1"`,
		`v endswith "7"`,
		`b startswith "t"`,
		`f contains "."`,
		`k contains ""`,
		`1.5 < 2`,
		`"a" == "a"`,
		`null == null`,
		`true`,
		`false`,
		`v is null or f is null`,
		`not (k is null) and not (v > 5 or b == false)`,
		`v == f or k == v`,
		`b == v`,
		`k < g`,
	}
	forEachFusedDataset(t, func(t *testing.T, datasetIndex int, comparison *pathComparison, mode fusedMode) {
		fused := 0
		for _, condition := range conditions {
			if comparison.usesFusedPath(t, mode, []string{"where " + condition}) {
				fused++
			}
			comparison.usesFusedPath(t, mode, []string{"where " + condition, "agg count() sum(f) min(v) max(k) by b, g"})
		}
		if fusedDatasets[datasetIndex].name == "plain" && fused == 0 {
			t.Error("no condition used the fused path")
		}
	})
}
