package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/corrupt952/tbdsh/internal/syntax"
	"github.com/corrupt952/tbdsh/internal/table"
)

type fusedMode struct {
	name   string
	limits streamLimits
}

var (
	loadsWholeFile = fusedMode{name: "bulk", limits: streamLimits{loadedFileBytes: 1 << 40, chunkBytes: 4 << 20}}
	streamsFile    = fusedMode{name: "stream", limits: streamLimits{loadedFileBytes: 1, chunkBytes: 1024}}
	fusedModes     = []fusedMode{loadsWholeFile, streamsFile}
)

type pathComparison struct {
	session *Session
	path    string
	opened  *table.Table
	openErr error
}

func newPathComparison(s *Session, path string) *pathComparison {
	opened, err := s.openFileAsTable(path)
	return &pathComparison{session: s, path: path, opened: opened, openErr: err}
}

func (c *pathComparison) regular(commands []*syntax.Command) (*table.Table, error) {
	tbl, err := c.opened, c.openErr
	for _, cmd := range commands {
		if err != nil {
			return nil, err
		}
		switch name := cmd.Args[0].Raw; name {
		case "where":
			tbl, err = c.session.opWhere(tbl, cmd.RawArgs)
		case "agg":
			tbl, err = opAgg(tbl, cmd.RawArgs)
		default:
			return nil, fmt.Errorf("unexpected stage %q", name)
		}
	}
	return tbl, err
}

func pipelineCommands(t *testing.T, src string) []*syntax.Command {
	t.Helper()
	prog, err := syntax.Parse(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return prog.Stmts[0].(*syntax.PipelineStmt).Pipeline.Commands
}

func describeTableDifference(got, want *table.Table) string {
	if got == nil || want == nil {
		return fmt.Sprintf("table presence: fused=%v regular=%v", got != nil, want != nil)
	}
	if len(got.Cols) != len(want.Cols) {
		return fmt.Sprintf("column count: fused=%v regular=%v", columnNames(got), columnNames(want))
	}
	for ci := range want.Cols {
		g, w := &got.Cols[ci], &want.Cols[ci]
		if g.Name != w.Name || g.Type != w.Type || g.Unit != w.Unit {
			return fmt.Sprintf("column %d: fused=%s/%s/%s regular=%s/%s/%s", ci, g.Name, g.Type, g.Unit, w.Name, w.Type, w.Unit)
		}
		if g.Len() != w.Len() {
			return fmt.Sprintf("column %s rows: fused=%d regular=%d", w.Name, g.Len(), w.Len())
		}
	}
	for r := 0; r < want.RowCount(); r++ {
		for ci := range want.Cols {
			g, w := &got.Cols[ci], &want.Cols[ci]
			if g.IsNull(r) != w.IsNull(r) {
				return fmt.Sprintf("row %d column %s null: fused=%v regular=%v", r, w.Name, g.IsNull(r), w.IsNull(r))
			}
			if w.IsNull(r) {
				continue
			}
			same := g.CellRawString(r) == w.CellRawString(r)
			if w.Type == table.ColF64 {
				same = math.Float64bits(g.F64[r]) == math.Float64bits(w.F64[r])
			}
			if !same {
				return fmt.Sprintf("row %d column %s: fused=%q regular=%q", r, w.Name, g.CellRawString(r), w.CellRawString(r))
			}
		}
	}
	return ""
}

func columnNames(tbl *table.Table) []string {
	names := make([]string, len(tbl.Cols))
	for i := range tbl.Cols {
		names[i] = tbl.Cols[i].Name
	}
	return names
}

func (c *pathComparison) usesFusedPath(t *testing.T, mode fusedMode, stages []string) bool {
	t.Helper()
	query := strings.Join(stages, " | ")
	commands := pipelineCommands(t, "open "+c.path+" | "+query)
	plan, consumed, fused := c.session.planFusedPrefix(commands)
	if !fused {
		return false
	}
	plan.limits = mode.limits
	got, fused := plan.run(context.Background())
	if !fused {
		return false
	}
	want, wantErr := c.regular(commands[1:])
	if wantErr != nil {
		t.Errorf("%s: fused path succeeded, regular path failed: %v", query, wantErr)
		return true
	}
	if consumed != len(stages)+1 {
		t.Errorf("%s: consumed %d stages, want %d", query, consumed, len(stages)+1)
	}
	if diff := describeTableDifference(got, want); diff != "" {
		t.Errorf("%s: %s", query, diff)
	}
	return true
}

type fusedDataset struct {
	name string
	rows func() [][]string
}

var fusedDatasetHeader = []string{"k", "g", "v", "f", "b"}

func repeatRows(n int, row func(i int) []string) func() [][]string {
	return func() [][]string {
		rows := make([][]string, n)
		for i := range rows {
			rows[i] = row(i)
		}
		return rows
	}
}

func pick(i int, values ...string) string { return values[i%len(values)] }

var fusedDatasets = []fusedDataset{
	{"plain", repeatRows(1200, func(i int) []string {
		return []string{
			pick(i*7, "zeta", "alpha", "mid", "beta", "omega"),
			pick(i/3, "x", "y", "z"),
			strconv.Itoa(i%97 - 20),
			fmt.Sprintf("%d.%02d", i%53, i%100),
			pick(i, "true", "false", "false"),
		}
	})},
	{"nulls", repeatRows(700, func(i int) []string {
		return []string{
			pick(i, "", "a", "b", "", "c"),
			pick(i/2, "x", "", "y"),
			pick(i, "", "1", "2", "3", "", "5", "-7"),
			pick(i, "0.1", "", "0.2", "0.3", "0.7"),
			pick(i, "", "true", "false"),
		}
	})},
	{"noncanonical_numbers", repeatRows(700, func(i int) []string {
		return []string{
			pick(i, "007", "7", "+7", "0", "-0", "10"),
			pick(i/2, "1.50", "1.5", "1e3", "1000", "-0.0", "0"),
			pick(i, "007", "7", "+7", "010"),
			pick(i, "1.50", "1.5", "0.1", "1e3", "1234567.5"),
			pick(i, "TRUE", "true", "False", "fAlSe"),
		}
	})},
	{"int_becomes_float_after_sample", repeatRows(700, func(i int) []string {
		v, f := strconv.Itoa(i%11), strconv.Itoa(i%5)
		if i == 400 {
			v = "2.25"
		}
		if i > 350 && i%3 == 0 {
			f += ".125"
		}
		return []string{v, pick(i, "x", "y"), v, f, "true"}
	})},
	{"negative_zero_becomes_float_after_sample", repeatRows(700, func(i int) []string {
		v := pick(i, "-0", "0", "1")
		if i == 400 {
			v = "1.5"
		}
		return []string{v, "x", v, "-0.0", "true"}
	})},
	{"number_becomes_text_after_sample", repeatRows(700, func(i int) []string {
		k, v, f := strconv.Itoa(i%11), fmt.Sprintf("%03d", i%13), fmt.Sprintf("%d.50", i%5)
		if i == 500 {
			k, v, f = "oops", "n/a", "unknown"
		}
		return []string{k, pick(i, "x", "y"), v, f, "false"}
	})},
	{"empty_until_after_sample", repeatRows(700, func(i int) []string {
		k, g, v, f, b := "", "", "", "", ""
		if i > 300 {
			k, g, v, f, b = pick(i, "late", "later"), "x", strconv.Itoa(i%7), "1.5", "true"
		}
		return []string{k, g, v, f, b}
	})},
	{"values_start_at_sample_boundary", repeatRows(700, func(i int) []string {
		k, v := "", ""
		if i >= typeSampleRows-1 {
			k = strconv.Itoa(i % 5)
		}
		if i >= typeSampleRows {
			v = strconv.Itoa(i % 7)
		}
		return []string{k, "x", v, "1.5", "true"}
	})},
	{"text_empty_until_after_sample", repeatRows(700, func(i int) []string {
		k := ""
		if i > 300 {
			k = pick(i, "late", "later", "")
		}
		return []string{k, k, strconv.Itoa(i % 7), "1.5", "true"}
	})},
	{"bool_mixtures", repeatRows(700, func(i int) []string {
		k, g, b := pick(i, "true", "false", "TRUE"), pick(i, "true", "1", "0"), pick(i, "true", "false")
		if i == 450 {
			b = "maybe"
		}
		return []string{k, g, pick(i, "true", "2", "3.5"), pick(i, "false", "1"), b}
	})},
	{"large_integers", repeatRows(700, func(i int) []string {
		return []string{
			pick(i, "9007199254740993", "9007199254740992", "9223372036854775807", "-9223372036854775808"),
			pick(i, "x", "y", "z"),
			pick(i, "9007199254740993", "9223372036854775807", "1", "-9223372036854775808", "9223372036854775806"),
			pick(i, "99999999999999999999", "1", "9007199254740993"),
			"true",
		}
	})},
	{"text_lookalikes", repeatRows(700, func(i int) []string {
		return []string{
			pick(i, " 5", "5", "5 ", "NaN", "inf", "-", "+", ".", "1_000", "0x10"),
			pick(i, "naïve", "ascii", "é", "a:b", "with space"),
			pick(i, "NaN", "1", "2"),
			pick(i, "Infinity", "1.5"),
			pick(i, "yes", "true"),
		}
	})},
	{"type_decided_by_filtered_rows", repeatRows(700, func(i int) []string {
		v, f, b := strconv.Itoa(i%9), strconv.Itoa(i%4), "true"
		k := "keep"
		if i%50 == 49 {
			k, v, f, b = "skip", "0.5", "text", "7"
		}
		return []string{k, pick(i, "1", "2"), v, f, b}
	})},
	{"many_groups", repeatRows(1500, func(i int) []string {
		return []string{fmt.Sprintf("key-%d", (i*7919)%1200), strconv.Itoa(i % 900), strconv.Itoa(i), fmt.Sprintf("%d.%d", i, i%7), "false"}
	})},
	{"mixed_numbers_and_text", repeatRows(700, func(i int) []string {
		k, g, v, f, b := pick(i, "1234567", "7"), pick(i, "1.50", "1e3", "-0"), strconv.Itoa(i%11), "1.50", "true"
		if i == 600 {
			k, g, v, f, b = "x", "y", "n/a", "true", "1.50"
		}
		return []string{k, g, v, f, b}
	})},
	{"integers_beyond_int64", repeatRows(700, func(i int) []string {
		k, v, f := strconv.Itoa(i%3), strconv.Itoa(i%11), "1.50"
		if i == 600 {
			k, v, f = "12345678901234567890", "-9223372036854775809", "99999999999999999999"
		}
		return []string{k, pick(i, "99999999999999999999", "1"), v, f, "true"}
	})},
}

func fusedStageCombinations(datasetIndex int) [][]string {
	wheres := []string{
		`v > 5`,
		`v >= 2.5`,
		`v == 7`,
		`v != 7`,
		`v == "7"`,
		`v < -3`,
		`3 <= v`,
		`f > 1`,
		`f == 1.5`,
		`f startswith "1."`,
		`k == "alpha" or k == "a" or k == "keep"`,
		`k != "alpha"`,
		`k > "b" and k <= "zzz"`,
		`k == 7`,
		`k contains "a"`,
		`k endswith "0"`,
		`"a" < k`,
		`b == true`,
		`b != true`,
		`b < true`,
		`b == "true"`,
		`b != 1`,
		`k == g`,
		`v < f`,
		`v != k`,
		`v contains g`,
		`v is null`,
		`v is not null and not (k contains "a")`,
		`not (v > 5)`,
		`not b`,
		`b and v > 2`,
		`k == null`,
		`v > 1KiB`,
		`1 == 1`,
		`"x" contains "y"`,
		`absent == 1`,
		`absent is null`,
		`v == fused_limit`,
	}
	metrics := []string{
		`count()`,
		`count(*) count(k) count(v) count(b)`,
		`sum(v) avg(v) min(v) max(v)`,
		`total=sum(f), mean=avg(f), lo=min(f), hi=max(f)`,
		`sum(k) avg(k) min(k) max(k) sum(b) avg(b)`,
	}
	groups := []string{``, ` by k`, ` by v`, ` by f`, ` by b`, ` by k, g`, ` by g v b`}

	var out [][]string
	for wi, where := range wheres {
		agg := metrics[(wi+datasetIndex)%len(metrics)] + groups[(wi*2+datasetIndex*3)%len(groups)]
		out = append(out, []string{"where " + where}, []string{"where " + where, "agg " + agg})
	}
	for _, metric := range metrics {
		for _, group := range groups {
			out = append(out, []string{"agg " + metric + group})
		}
	}
	return append(out,
		[]string{"agg sum(absent)"},
		[]string{"agg count(absent) by k"},
		[]string{"agg count() by absent"},
		[]string{"agg count() by k k"},
		[]string{"agg a=count(), a=sum(v) by k"},
	)
}

var fusedFileEncodings = []struct {
	ext    string
	encode func(header []string, rows [][]string) string
}{
	{"csv", encodeDelimitedRows(",")},
	{"tsv", encodeDelimitedRows("\t")},
	{"ndjson", encodeNDJSONRows},
	{"ltsv", encodeLTSVRows},
}

func encodeDelimitedRows(delim string) func([]string, [][]string) string {
	return func(header []string, rows [][]string) string {
		var b strings.Builder
		b.WriteString(strings.Join(header, delim) + "\n")
		for _, row := range rows {
			b.WriteString(strings.Join(row, delim) + "\n")
		}
		return b.String()
	}
}

func encodeNDJSONRows(header []string, rows [][]string) string {
	var b strings.Builder
	for ri, row := range rows {
		b.WriteByte('{')
		written := 0
		for ci, cell := range row {
			value := jsonLiteral(cell)
			if cell == "" {
				switch (ri + ci) % 3 {
				case 0:
					continue
				case 1:
					value = "null"
				}
			}
			if written > 0 {
				b.WriteString(", ")
			}
			written++
			fmt.Fprintf(&b, "%q: %s", header[ci], value)
		}
		b.WriteString("}\n")
	}
	return b.String()
}

func jsonLiteral(cell string) string {
	if cell == "true" || cell == "false" {
		return cell
	}
	if f, err := strconv.ParseFloat(cell, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return cell
	}
	encoded, _ := json.Marshal(cell)
	return string(encoded)
}

func encodeLTSVRows(header []string, rows [][]string) string {
	var b strings.Builder
	for ri, row := range rows {
		written := 0
		for ci, cell := range row {
			if cell == "" && (ri+ci)%2 == 0 {
				continue
			}
			if written > 0 {
				b.WriteByte('\t')
			}
			written++
			b.WriteString(header[ci] + ":" + cell)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestFusedPipeline_AllFormatsModesAndStages_MatchRegularPath(t *testing.T) {
	forEachFusedDataset(t, func(t *testing.T, datasetIndex int, comparison *pathComparison, mode fusedMode) {
		combinations := fusedStageCombinations(datasetIndex)
		fusedCount := 0
		for _, stages := range combinations {
			if comparison.usesFusedPath(t, mode, stages) {
				fusedCount++
			}
		}
		if fusedDatasets[datasetIndex].name == "plain" && fusedCount < len(combinations)*3/4 {
			t.Errorf("only %d of %d combinations used the fused path", fusedCount, len(combinations))
		}
	})
}

func forEachFusedDataset(t *testing.T, check func(t *testing.T, datasetIndex int, comparison *pathComparison, mode fusedMode)) {
	t.Helper()
	dir := t.TempDir()
	for i := range fusedDatasets {
		index, dataset := i, fusedDatasets[i]
		t.Run(dataset.name, func(t *testing.T) {
			t.Parallel()
			rows := dataset.rows()
			for _, format := range fusedFileEncodings {
				path := filepath.Join(dir, dataset.name+"."+format.ext)
				if err := os.WriteFile(path, []byte(format.encode(fusedDatasetHeader, rows)), 0o644); err != nil {
					t.Fatal(err)
				}
				s := newFusedTestSession(t, dir)
				s.vars["fused_limit"] = "7"
				comparison := newPathComparison(s, path)
				for _, mode := range fusedModes {
					t.Run(format.ext+"/"+mode.name, func(t *testing.T) { check(t, index, comparison, mode) })
				}
			}
		})
	}
}

func TestFusedPipeline_UnusualFiles_MatchRegularPath(t *testing.T) {
	files := []struct{ name, content string }{
		{"empty.csv", ""},
		{"header_only.csv", "k,v\n"},
		{"header_only_without_newline.csv", "k,v"},
		{"blank_first_line.csv", "\nk,v\na,1\n"},
		{"blank_body.csv", "k,v\n  \n \n"},
		{"blank_body.tsv", "k\tv\n\t\n\t\n"},
		{"crlf.csv", "k,v\r\na,1\r\n\r\nb,2\r\na,3"},
		{"stray_cr.csv", "k,v\n\ra,1\n\r\r\nb,2\ra\n"},
		{"ragged.csv", "k,v,g\na\nb,2\nc,3,x,extra,more\n,,\n"},
		{"int_text_after_sample.ndjson", strings.Repeat("{\"k\":1234567,\"v\":1.50}\n", 3000) + "{\"k\":\"x\",\"v\":\"y\"}\n"},
		{"big_integer_after_sample.ndjson", strings.Repeat("{\"k\":1,\"v\":1}\n", 3000) + "{\"k\":12345678901234567890,\"v\":2}\n"},
		{"duplicate_header.csv", "k,v,v,k\na,1,10,z\nb,2,20,y\n"},
		{"quoted.csv", "k,v\n\"a,b\",1\n\"line\nbreak\",2\na,3\n"},
		{"quoted_header.csv", "\"k\",\"v\"\na,1\nb,2\n"},
		{"unterminated_quote.csv", "k,v\n\"a,1\nb,2\n"},
		{"nul_bytes.csv", "k,g,v\na\x00\x02b,c,1\na,b\x00\x02c,2\n"},
		{"bom.csv", byteOrderMark + "k,v\na,1\nb,2\n"},
		{"bom.tsv", byteOrderMark + "k\tv\na\t1\nb\t2\n"},
		{"bom.ndjson", byteOrderMark + "{\"k\":\"a\",\"v\":1}\n{\"k\":\"b\",\"v\":2}\n"},
		{"bom.ltsv", byteOrderMark + "k:a\tv:1\nk:b\tv:2\n"},
		{"bom_only.csv", byteOrderMark},
		{"empty.ndjson", ""},
		{"blank.ndjson", "\n \n"},
		{"empty_objects.ndjson", "{}\n{}\n"},
		{"some_empty_objects.ndjson", "{}\n{\"k\":\"a\",\"v\":1}\n{}\n"},
		{"spaces.ndjson", "  \n {\"k\" : \"a\" ,\t\"v\" : 1 } \r\n\r\n{\"v\":2,\"k\":\"b\"}  "},
		{"escapes.ndjson", "{\"k\":\"a\\nb\",\"v\":1}\n{\"k\":\"caf\\u00e9\",\"v\":2}\n{\"\\u006b\":\"a\\nb\",\"v\":3}\n"},
		{"nested.ndjson", "{\"k\":{\"x\":[1,2]},\"v\":[1]}\n{\"k\":{\"x\":[1,2]},\"v\":2}\n"},
		{"duplicate_keys.ndjson", "{\"k\":\"x\",\"k\":1,\"v\":1.5,\"v\":2}\n{\"k\":2,\"v\":3}\n"},
		{"empty_strings.ndjson", "{\"k\":\"\",\"g\":\"\",\"v\":1}\n{\"k\":null,\"g\":\"\",\"v\":2}\n{\"g\":null,\"v\":3}\n"},
		{"int_float_text.ndjson", "{\"k\":1234567,\"v\":1}\n{\"k\":1.5,\"v\":2}\n{\"k\":\"x\",\"v\":3}\n{\"k\":1234567,\"v\":4}\n"},
		{"numbers_as_text.ndjson", "{\"k\":007,\"v\":1}\n{\"k\":7,\"v\":2}\n{\"k\":\"7\",\"v\":3}\n{\"k\":true,\"v\":4}\n{\"k\":\"true\",\"v\":4}\n"},
		{"missing_comma.ndjson", "{\"k\":\"a\" \"v\":1}\n{\"k\":\"b\",\"v\":2}\n"},
		{"extra_commas.ndjson", "{\"k\":\"a\",,\"v\":1,}\n{\"k\":\"b\",\"v\":2}\n"},
		{"broken_other_value.ndjson", "{\"k\":\"a\",\"v\":1,\"o\":oops}\n{\"k\":\"b\",\"v\":2}\n"},
		{"broken_other_escape.ndjson", "{\"k\":\"a\",\"v\":1,\"o\":\"\\q\"}\n{\"k\":\"b\",\"v\":2}\n"},
		{"control_character.ndjson", "{\"k\":\"a\",\"v\":1,\"o\":\"\x01\"}\n{\"k\":\"b\",\"v\":2}\n"},
		{"truncated.ndjson", "{\"k\":\"a\",\"v\":1}\n{\"k\":\"b\",\"v\":\n"},
		{"trailing_garbage.ndjson", "{\"k\":\"a\",\"v\":1}\n{\"k\":\"b\",\"v\":2} x\n"},
		{"array.ndjson", "[{\"k\":\"a\",\"v\":1}]\n"},
		{"pretty.ndjson", "{\n\"k\":\"a\",\n\"v\":1\n}\n"},
		{"sparse_keys.ndjson", "{\"a\":1,\"k\":\"x\"}\n{\"v\":2,\"k\":\"y\"}\n{\"z\":1.5,\"v\":3}\n"},
		{"empty.ltsv", ""},
		{"no_labels.ltsv", "abc\tdef\n:x\n"},
		{"empty_values.ltsv", "k:\tv:\nk:a\tv:1\nk:\tv:2\n"},
		{"only_empty_values.ltsv", "k:\tv:\nk:\n"},
		{"label_only_in_skipped_line.ltsv", "g:\tb:\nk:a\tv:1\n"},
		{"duplicate_labels.ltsv", "k:a\tk:b\tv:x\tv:1\nk:b\tv:2\tv:\n"},
		{"colons_and_junk.ltsv", "junk\tk:a:b\tv:1\t:none\r\n\r\nk:a:b\tv:2\r\n"},
		{"sparse_labels.ltsv", "a:1\tk:x\nv:2\tk:y\nz:1.5\tv:3\n"},
	}
	queries := [][]string{
		{"agg count()"},
		{"agg count() count(v) sum(v) avg(v) min(v) max(v)"},
		{"agg count() sum(v) by k"},
		{"agg count() by k, g"},
		{"agg count() by v"},
		{"where v >= 2"},
		{"where v >= 2", "agg count() sum(v) by k"},
		{"where k == \"a\""},
		{"where k == \"a\"", "agg count()"},
		{"where k == \"7\"", "agg count() by k"},
		{"where v is null", "agg count()"},
		{"where not (k == \"a\")", "agg count() max(v) by k"},
		{"where v == 12345"},
		{"where v == 12345", "agg count() by k"},
		{"where g == \"\"", "agg count() by g"},
	}
	dir := t.TempDir()
	for _, file := range files {
		path := filepath.Join(dir, file.name)
		if err := os.WriteFile(path, []byte(file.content), 0o644); err != nil {
			t.Fatal(err)
		}
		comparison := newPathComparison(newFusedTestSession(t, dir), path)
		for _, mode := range fusedModes {
			t.Run(file.name+"/"+mode.name, func(t *testing.T) {
				for _, stages := range queries {
					comparison.usesFusedPath(t, mode, stages)
				}
			})
		}
	}
}

func TestFusedPipeline_RepeatedParallelRuns_ReturnSameRowsAndSums(t *testing.T) {
	dir := t.TempDir()
	rows := repeatRows(20000, func(i int) []string {
		return []string{fmt.Sprintf("key-%d", (i*7919)%311), "x", strconv.Itoa(i), fmt.Sprintf("%d.%d", i%1009, i%997), "true"}
	})()
	path := filepath.Join(dir, "repeat.csv")
	if err := os.WriteFile(path, []byte(encodeDelimitedRows(",")(fusedDatasetHeader, rows)), 0o644); err != nil {
		t.Fatal(err)
	}
	comparison := newPathComparison(newFusedTestSession(t, dir), path)
	for _, mode := range fusedModes {
		t.Run(mode.name, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				if !comparison.usesFusedPath(t, mode, []string{"agg count() sum(f) avg(f) by k"}) {
					t.Fatal("query did not use the fused path")
				}
			}
		})
	}
}
