package syntax

import "fmt"

func VisitPipelines(stmts []Stmt, visit func(*Pipeline)) {
	for _, stmt := range stmts {
		visitStmt(stmt, visit)
	}
}

func visitStmt(stmt Stmt, visit func(*Pipeline)) {
	switch s := stmt.(type) {
	case nil, *ExportStmt, *AliasStmt:
	case *PipelineStmt:
		visit(s.Pipeline)
	case *LetStmt:
		visit(s.Pipeline)
	case *ListStmt:
		visitStmt(s.Left, visit)
		visitStmt(s.Right, visit)
	case *IfStmt:
		visitStmt(s.Cond.Command, visit)
		VisitPipelines(s.Body, visit)
		VisitPipelines(s.ElseBody, visit)
	case *WhileStmt:
		visitStmt(s.Cond.Command, visit)
		VisitPipelines(s.Body, visit)
	case *ForStmt:
		VisitPipelines(s.Body, visit)
	case *FnStmt:
		VisitPipelines(s.Body, visit)
	case *TryStmt:
		VisitPipelines(s.Body, visit)
		VisitPipelines(s.CatchBody, visit)
	case *SandboxStmt:
		VisitPipelines(s.Body, visit)
	default:
		panic(fmt.Sprintf("syntax: %T is not handled by VisitPipelines", stmt))
	}
}
