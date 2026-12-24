package engine

import "testing"

const groupRows = "k,v\nb,2\na,\nb,1\na,3\n,9\n"

func TestAgg_EveryFunctionByGroup_MatchesSQLite(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.csv": groupRows})
	query := "open g.csv | agg count() count(v) SUM(v) avg(v) min(v) max(v) p95(v) by k"
	for column, want := range map[string][]string{
		"k":       {"b", "a", "null"},
		"count":   {"2", "2", "1"},
		"count_v": {"2", "1", "1"},
		"sum_v":   {"3", "3", "9"},
		"avg_v":   {"1.5", "3", "9"},
		"min_v":   {"1", "3", "9"},
		"max_v":   {"2", "3", "9"},
		"p95_v":   {"2", "3", "9"},
	} {
		assertColumn(t, s, query, column, want...)
	}
}

func TestAgg_NoRowsOrTextColumn_ReturnsNull(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.csv": groupRows, "e.csv": "k,v\n"})
	for _, query := range []string{
		"open e.csv | agg count() sum(v) avg(v) min(v) max(v) p95(v)",
		"open g.csv | where v > 100 | agg count() sum(v) avg(v) min(v) max(v) p95(v)",
	} {
		assertColumn(t, s, query, "count", "0")
		for _, column := range []string{"sum_v", "avg_v", "min_v", "max_v", "p95_v"} {
			assertColumn(t, s, query, column, "null")
		}
	}
	assertColumn(t, s, "open g.csv | agg min(k) p95(k) count(k)", "min_k", "null")
	assertColumn(t, s, "open g.csv | agg min(k) p95(k) count(k)", "p95_k", "null")
	assertColumn(t, s, "open g.csv | agg min(k) p95(k) count(k)", "count_k", "4")
}

func TestAgg_P95_UsesNearestRank(t *testing.T) {
	rows := "v\n"
	for _, v := range []string{"20", "3", "1", "2", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "21"} {
		rows += v + ".5\n"
	}
	s := operatorSession(t, map[string]string{"v.csv": rows})
	assertColumn(t, s, "open v.csv | agg p95(v)", "p95_v", "20.5")
}

func TestAgg_BadQueries_Fail(t *testing.T) {
	s := operatorSession(t, map[string]string{"g.csv": groupRows})
	for query, message := range map[string]string{
		"open g.csv | agg":                    "missing aggregate expressions",
		"open g.csv | agg by k":               "no aggregate expressions",
		"open g.csv | agg median(v)":          `unsupported function "median"`,
		"open g.csv | agg sum()":              "sum() requires a column name",
		"open g.csv | agg sum(v) extra":       `invalid aggregate term "extra"`,
		"open g.csv | agg sum(nosuch)":        `unknown column "nosuch"`,
		"open g.csv | agg count() by nosuch":  `unknown group column "nosuch"`,
		"open g.csv | agg count(nosuch) by k": `unknown column "nosuch"`,
	} {
		assertQueryFails(t, s, query, message)
	}
}
