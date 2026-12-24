package engine

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

func findLineColumn(tbl *table.Table) (*table.Column, error) {
	if tbl == nil {
		return nil, fmt.Errorf("no input table")
	}
	if idx := tbl.FindCol("line"); idx >= 0 && tbl.Cols[idx].Type == table.ColStr {
		return &tbl.Cols[idx], nil
	}
	for i := range tbl.Cols {
		if tbl.Cols[i].Type == table.ColStr {
			return &tbl.Cols[i], nil
		}
	}
	return nil, fmt.Errorf("input table has no string/line column")
}

func opSplitCol(tbl *table.Table, args []string) (*table.Table, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("split-col: usage: split-col <delim|ws> [col1 col2 ...]")
	}
	col, err := findLineColumn(tbl)
	if err != nil {
		return nil, fmt.Errorf("split-col: %w", err)
	}
	delim := args[0]
	colNames := args[1:]
	nRows := col.Len()

	splitRows := make([][]string, nRows)
	maxCols := len(colNames)
	for i := 0; i < nRows; i++ {
		if col.IsNull(i) {
			continue
		}
		line := col.StrAt(i)
		var fields []string
		if delim == "ws" {
			fields = strings.Fields(line)
		} else {
			fields = strings.Split(line, delim)
		}
		splitRows[i] = fields
		if len(colNames) == 0 && len(fields) > maxCols {
			maxCols = len(fields)
		}
	}

	if maxCols == 0 {
		return table.New(), nil
	}

	header := make([]string, maxCols)
	if len(colNames) > 0 {
		copy(header, colNames)
	} else {
		for i := 0; i < maxCols; i++ {
			header[i] = fmt.Sprintf("c%d", i)
		}
	}

	colRaw := make([][]string, maxCols)
	for ci := 0; ci < maxCols; ci++ {
		colRaw[ci] = make([]string, nRows)
		for ri := 0; ri < nRows; ri++ {
			if ci < len(splitRows[ri]) {
				colRaw[ci][ri] = splitRows[ri][ci]
			}
		}
	}
	return formats.BuildTableFromColumns(header, colRaw), nil
}

func opParse(tbl *table.Table, args []string) (*table.Table, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("parse: usage: parse <regex>")
	}
	col, err := findLineColumn(tbl)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	pattern := strings.Join(args, " ")
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("parse: invalid regex %q: %w", pattern, err)
	}

	subNames := re.SubexpNames()
	nGroups := len(subNames) - 1
	if nGroups <= 0 {
		return nil, fmt.Errorf("parse: regex must contain at least one capture group")
	}

	header := make([]string, nGroups)
	for i := 1; i <= nGroups; i++ {
		if subNames[i] != "" {
			header[i-1] = subNames[i]
		} else {
			header[i-1] = fmt.Sprintf("g%d", i)
		}
	}

	var matched [][]string
	nRows := col.Len()
	for i := 0; i < nRows; i++ {
		if col.IsNull(i) {
			continue
		}
		m := re.FindStringSubmatch(col.StrAt(i))
		if m == nil {
			continue
		}
		matched = append(matched, m[1:])
	}

	colRaw := make([][]string, nGroups)
	for ci := 0; ci < nGroups; ci++ {
		colRaw[ci] = make([]string, len(matched))
		for ri := 0; ri < len(matched); ri++ {
			if ci < len(matched[ri]) {
				colRaw[ci][ri] = matched[ri][ci]
			}
		}
	}
	return formats.BuildTableFromColumns(header, colRaw), nil
}
