// Package ast contains the parser's typed syntax tree. Nodes retain their
// leading token so runtime errors can point back to the source construct.
package ast

import "goonlang/internal/syntax/token"

type Node interface{ At() token.Token }
type Expr interface {
	Node
	exprNode()
}
type Stmt interface {
	Node
	stmtNode()
}

type Program struct{ Statements []Stmt }

type Literal struct {
	Token token.Token
	Value any
}

func (n *Literal) At() token.Token { return n.Token }
func (*Literal) exprNode()         {}

type Name struct {
	Token token.Token
	Value string
}

func (n *Name) At() token.Token { return n.Token }
func (*Name) exprNode()         {}

type Unary struct {
	Token token.Token
	Op    string
	Right Expr
}

func (n *Unary) At() token.Token { return n.Token }
func (*Unary) exprNode()         {}

type Binary struct {
	Token token.Token
	Left  Expr
	Op    string
	Right Expr
}

func (n *Binary) At() token.Token { return n.Token }
func (*Binary) exprNode()         {}

type List struct {
	Token token.Token
	Items []Expr
}

func (n *List) At() token.Token { return n.Token }
func (*List) exprNode()         {}

type MapItem struct {
	Key   Expr
	Value Expr
}
type Map struct {
	Token token.Token
	Items []MapItem
}

func (n *Map) At() token.Token { return n.Token }
func (*Map) exprNode()         {}

type Property struct {
	Token  token.Token
	Object Expr
	Name   string
}

func (n *Property) At() token.Token { return n.Token }
func (*Property) exprNode()         {}

type Index struct {
	Token  token.Token
	Object Expr
	Key    Expr
}

func (n *Index) At() token.Token { return n.Token }
func (*Index) exprNode()         {}

type Argument struct {
	Name  string
	Value Expr
}
type Call struct {
	Token  token.Token
	Callee Expr
	Args   []Argument
}

func (n *Call) At() token.Token { return n.Token }
func (*Call) exprNode()         {}

type FunctionExpr struct {
	Token      token.Token
	Name       string
	Params     []Parameter
	Body       []Stmt
	Expression Expr
	Async      bool
}

func (n *FunctionExpr) At() token.Token { return n.Token }
func (*FunctionExpr) exprNode()         {}

type Parameter struct {
	Name    string
	Default Expr
}

type ExprStmt struct {
	Token      token.Token
	Expression Expr
}

func (n *ExprStmt) At() token.Token { return n.Token }
func (*ExprStmt) stmtNode()         {}

type VarDecl struct {
	Token    token.Token
	Name     string
	Value    Expr
	Constant bool
}

func (n *VarDecl) At() token.Token { return n.Token }
func (*VarDecl) stmtNode()         {}

type Assign struct {
	Token  token.Token
	Target Expr
	Op     string
	Value  Expr
}

func (n *Assign) At() token.Token { return n.Token }
func (*Assign) stmtNode()         {}

type FnDecl struct {
	Token    token.Token
	Function *FunctionExpr
}

func (n *FnDecl) At() token.Token { return n.Token }
func (*FnDecl) stmtNode()         {}

type TypeDecl struct {
	Token  token.Token
	Name   string
	Parent string
	Body   []Stmt
}

func (n *TypeDecl) At() token.Token { return n.Token }
func (*TypeDecl) stmtNode()         {}

type IfBranch struct {
	Condition Expr
	Body      []Stmt
}
type IfStmt struct {
	Token    token.Token
	Branches []IfBranch
	Else     []Stmt
}

func (n *IfStmt) At() token.Token { return n.Token }
func (*IfStmt) stmtNode()         {}

type ForStmt struct {
	Token    token.Token
	Name     string
	Iterable Expr
	Body     []Stmt
}

func (n *ForStmt) At() token.Token { return n.Token }
func (*ForStmt) stmtNode()         {}

type WhileStmt struct {
	Token     token.Token
	Condition Expr
	Body      []Stmt
}

func (n *WhileStmt) At() token.Token { return n.Token }
func (*WhileStmt) stmtNode()         {}

type ReturnStmt struct {
	Token token.Token
	Value Expr
}

func (n *ReturnStmt) At() token.Token { return n.Token }
func (*ReturnStmt) stmtNode()         {}

type BreakStmt struct{ Token token.Token }

func (n *BreakStmt) At() token.Token { return n.Token }
func (*BreakStmt) stmtNode()         {}

type ContinueStmt struct{ Token token.Token }

func (n *ContinueStmt) At() token.Token { return n.Token }
func (*ContinueStmt) stmtNode()         {}

type ImportStmt struct {
	Token  token.Token
	Module string
	Alias  string
	Names  []ImportName
}

func (n *ImportStmt) At() token.Token { return n.Token }
func (*ImportStmt) stmtNode()         {}

type ImportName struct {
	Name  string
	Alias string
}

type RaiseStmt struct {
	Token token.Token
	Value Expr
}

func (n *RaiseStmt) At() token.Token { return n.Token }
func (*RaiseStmt) stmtNode()         {}

type TryStmt struct {
	Token     token.Token
	Body      []Stmt
	CatchName string
	Catch     []Stmt
	Finally   []Stmt
}

func (n *TryStmt) At() token.Token { return n.Token }
func (*TryStmt) stmtNode()         {}

type MatchCase struct {
	Pattern Expr
	Body    []Stmt
}
type MatchStmt struct {
	Token token.Token
	Value Expr
	Cases []MatchCase
}

func (n *MatchStmt) At() token.Token { return n.Token }
func (*MatchStmt) stmtNode()         {}

type YieldStmt struct {
	Token token.Token
	Value Expr
}

func (n *YieldStmt) At() token.Token { return n.Token }
func (*YieldStmt) stmtNode()         {}

type WithStmt struct {
	Token    token.Token
	Resource Expr
	Name     string
	Body     []Stmt
}

func (n *WithStmt) At() token.Token { return n.Token }
func (*WithStmt) stmtNode()         {}
