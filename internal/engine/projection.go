package engine

import (
	"fmt"
	"strings"

	"github.com/corrupt952/tbdsh/internal/table"
)

func opSelect(tbl *table.Table, cols []string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("select: no input table")
	}
	if len(cols) == 0 {
		return tbl, nil
	}
	out := table.New()
	for _, raw := range cols {
		for _, name := range splitCommaWords(raw) {
			ci := tbl.FindCol(name)
			if ci < 0 {
				return nil, &unknownColumnError{fmt.Sprintf("select: unknown column %q", name)}
			}
			out.Cols = append(out.Cols, cloneColumn(&tbl.Cols[ci]))
		}
	}
	return out, nil
}

func opDrop(tbl *table.Table, cols []string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("drop: no input table")
	}
	dropped := make(map[string]bool)
	for _, raw := range cols {
		for _, name := range splitCommaWords(raw) {
			if tbl.FindCol(name) < 0 {
				return nil, &unknownColumnError{fmt.Sprintf("drop: unknown column %q", name)}
			}
			dropped[name] = true
		}
	}
	out := table.New()
	for i := range tbl.Cols {
		if !dropped[tbl.Cols[i].Name] {
			out.Cols = append(out.Cols, cloneColumn(&tbl.Cols[i]))
		}
	}
	return out, nil
}

func opRename(tbl *table.Table, args []string) (*table.Table, error) {
	if tbl == nil {
		return nil, fmt.Errorf("rename: no input table")
	}
	out := cloneTable(tbl)
	renamed := make(map[int]bool)
	for i := 0; i < len(args); i++ {
		var oldName, newName string
		if eq := strings.IndexByte(args[i], '='); eq > 0 {
			oldName = strings.TrimSpace(args[i][:eq])
			newName = strings.TrimSpace(args[i][eq+1:])
		} else {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("rename: expected <old> <new> or <old>=<new>")
			}
			oldName, newName = args[i], args[i+1]
			i++
		}
		ci := tbl.FindCol(oldName)
		if ci < 0 {
			return nil, fmt.Errorf("rename: unknown column %q", oldName)
		}
		if renamed[ci] {
			return nil, fmt.Errorf("rename: column %q renamed twice", oldName)
		}
		renamed[ci] = true
		out.Cols[ci].Name = newName
	}
	uses := make(map[string]int)
	for _, c := range out.Cols {
		uses[c.Name]++
	}
	for i, c := range out.Cols {
		if renamed[i] && uses[c.Name] > 1 {
			return nil, fmt.Errorf("rename: duplicate column name %q", c.Name)
		}
	}
	return out, nil
}

func splitCommaWords(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
