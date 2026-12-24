package syntax

type Program struct {
	Stmts []Stmt
}

type Stmt interface {
	stmtNode()
}

type ListStmt struct {
	Left  Stmt
	Op    string
	Right Stmt
}

type PipelineStmt struct {
	Pipeline *Pipeline
}

type Pipeline struct {
	Commands   []*Command
	Background bool
	Negated    bool
}

type Command struct {
	Env       []Assignment
	Args      []Word
	RawArgs   string
	Redirects []Redirect
	Remote    *RemoteQuery
}

type RemoteQuery struct {
	Node string
	Ops  []string
}

type RedirectKind int

const (
	RedirIn RedirectKind = iota
	RedirOut
	RedirAppend
	RedirErrOut
	RedirErrAppend
	RedirErrToOut
	RedirOutToErr
	RedirAllOut
	RedirAllAppend
	RedirHereDoc
	RedirHereString
)

type Redirect struct {
	Kind   RedirectKind
	Target Word
}

type Condition struct {
	Expr    Expr
	Command Stmt
}

type IfStmt struct {
	Cond     Condition
	Body     []Stmt
	ElseBody []Stmt
}

type WhileStmt struct {
	Cond Condition
	Body []Stmt
}

type ForStmt struct {
	Var   string
	Items []Word
	Body  []Stmt
}

type FnStmt struct {
	Name   string
	Params []string
	Body   []Stmt
}

type TryStmt struct {
	Body      []Stmt
	CatchVar  string
	CatchBody []Stmt
}

type LetStmt struct {
	Name     string
	Pipeline *Pipeline
}

type SandboxStmt struct {
	ReadOnly bool
	Body     []Stmt
}

type ExportStmt struct {
	Assignments []Assignment
	HasValue    bool
}

type AliasStmt struct {
	Kind  string
	Name  string
	Value Word
}

func (*ListStmt) stmtNode()     {}
func (*PipelineStmt) stmtNode() {}
func (*IfStmt) stmtNode()       {}
func (*WhileStmt) stmtNode()    {}
func (*ForStmt) stmtNode()      {}
func (*FnStmt) stmtNode()       {}
func (*TryStmt) stmtNode()      {}
func (*LetStmt) stmtNode()      {}
func (*SandboxStmt) stmtNode()  {}
func (*ExportStmt) stmtNode()   {}
func (*AliasStmt) stmtNode()    {}

type Expr interface {
	exprNode()
}

type LiteralKind int

const (
	LitInt LiteralKind = iota
	LitFloat
	LitString
	LitBool
	LitNull
	LitBytes
	LitDuration
)

type LiteralExpr struct {
	Kind LiteralKind
	Raw  string
	I64  int64
	F64  float64
	Str  string
	Bool bool
}

type IdentExpr struct {
	Name string
}

type UnaryExpr struct {
	Op    string
	Right Expr
}

type BinaryExpr struct {
	Op    string
	Left  Expr
	Right Expr
}

type IsNullExpr struct {
	Target Expr
	Not    bool
}

type CallExpr struct {
	Name string
	Args []Expr
}

func (*LiteralExpr) exprNode() {}
func (*IdentExpr) exprNode()   {}
func (*UnaryExpr) exprNode()   {}
func (*BinaryExpr) exprNode()  {}
func (*IsNullExpr) exprNode()  {}
func (*CallExpr) exprNode()    {}
