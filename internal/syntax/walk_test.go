package syntax

import (
	goast "go/ast"
	goparser "go/parser"
	gotoken "go/token"
	"reflect"
	"strings"
	"testing"
)

func TestVisitPipelines_EveryStatementKind_VisitsItsPipelines(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"PipelineStmt": {"a | b", "a|b"},
		"ListStmt":     {"a && b || c", "a b c"},
		"IfStmt":       {"if cond { a } else if other { b } else { c }", "cond a other b c"},
		"WhileStmt":    {"while cond { a }", "cond a"},
		"ForStmt":      {"for x in 1 2 { a; b }", "a b"},
		"FnStmt":       {"fn f(x) { a }", "a"},
		"TryStmt":      {"try { a } catch e { b }", "a b"},
		"LetStmt":      {"let x = a | b", "a|b"},
		"SandboxStmt":  {"sandbox --ro { a }", "a"},
		"ExportStmt":   {"export A=1", ""},
		"AliasStmt":    {"alias x=y", ""},
	}
	for _, kind := range declaredStatementKinds(t) {
		tc, ok := cases[kind]
		if !ok {
			t.Errorf("%s has no case: teach VisitPipelines and this test about it", kind)
			continue
		}
		stmts := mustParse(t, tc.src)
		if got := reflect.TypeOf(stmts[0]).Elem().Name(); got != kind {
			t.Errorf("%q parsed as %s, want %s", tc.src, got, kind)
		}
		var visited []string
		VisitPipelines(stmts, func(pl *Pipeline) {
			var names []string
			for _, cmd := range pl.Commands {
				names = append(names, cmd.Args[0].Raw)
			}
			visited = append(visited, strings.Join(names, "|"))
		})
		if got := strings.Join(visited, " "); got != tc.want {
			t.Errorf("%q visited %q, want %q", tc.src, got, tc.want)
		}
	}
}

func TestVisitPipelines_ExpressionCondition_VisitsOnlyTheBody(t *testing.T) {
	visits := 0
	VisitPipelines(mustParse(t, "if $x == 1 { a }; while $x == 1 { b }"), func(*Pipeline) { visits++ })
	if visits != 2 {
		t.Errorf("visited %d pipelines, want 2", visits)
	}
}

func declaredStatementKinds(t *testing.T) []string {
	t.Helper()
	file, err := goparser.ParseFile(gotoken.NewFileSet(), "ast.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, decl := range file.Decls {
		if fn, ok := decl.(*goast.FuncDecl); ok && fn.Recv != nil && fn.Name.Name == "stmtNode" {
			kinds = append(kinds, fn.Recv.List[0].Type.(*goast.StarExpr).X.(*goast.Ident).Name)
		}
	}
	if len(kinds) == 0 {
		t.Fatal("found no statement kinds in ast.go")
	}
	return kinds
}
