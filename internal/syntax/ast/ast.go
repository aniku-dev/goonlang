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

func (node *Literal) At() token.Token { return node.Token }
func (*Literal) exprNode()            {}

type Name struct {
	Token token.Token
	Value string
}

func (node *Name) At() token.Token { return node.Token }
func (*Name) exprNode()            {}

type Unary struct {
	Token token.Token
	Op    string
	Right Expr
}

func (node *Unary) At() token.Token { return node.Token }
func (*Unary) exprNode()            {}

type Binary struct {
	Token token.Token
	Left  Expr
	Op    string
	Right Expr
}

func (node *Binary) At() token.Token { return node.Token }
func (*Binary) exprNode()            {}

type List struct {
	Token token.Token
	Items []Expr
}

func (node *List) At() token.Token { return node.Token }
func (*List) exprNode()            {}

type MapItem struct {
	Key   Expr
	Value Expr
}
type Map struct {
	Token token.Token
	Items []MapItem
}

func (node *Map) At() token.Token { return node.Token }
func (*Map) exprNode()            {}

type Property struct {
	Token  token.Token
	Object Expr
	Name   string
}

func (node *Property) At() token.Token { return node.Token }
func (*Property) exprNode()            {}

type Index struct {
	Token  token.Token
	Object Expr
	Key    Expr
}

func (node *Index) At() token.Token { return node.Token }
func (*Index) exprNode()            {}

type Argument struct {
	Name  string
	Value Expr
}
type Call struct {
	Token  token.Token
	Callee Expr
	Args   []Argument
}

func (node *Call) At() token.Token { return node.Token }
func (*Call) exprNode()            {}

type FunctionExpr struct {
	Token      token.Token
	Name       string
	Params     []Parameter
	Body       []Stmt
	Expression Expr
	Async      bool
}

func (node *FunctionExpr) At() token.Token { return node.Token }
func (*FunctionExpr) exprNode()            {}

type Parameter struct {
	Name    string
	Default Expr
}

type ExprStmt struct {
	Token      token.Token
	Expression Expr
}

func (node *ExprStmt) At() token.Token { return node.Token }
func (*ExprStmt) stmtNode()            {}

type VarDecl struct {
	Token    token.Token
	Name     string
	Value    Expr
	Constant bool
}

func (node *VarDecl) At() token.Token { return node.Token }
func (*VarDecl) stmtNode()            {}

type Assign struct {
	Token  token.Token
	Target Expr
	Op     string
	Value  Expr
}

func (node *Assign) At() token.Token { return node.Token }
func (*Assign) stmtNode()            {}

type FnDecl struct {
	Token    token.Token
	Function *FunctionExpr
}

func (node *FnDecl) At() token.Token { return node.Token }
func (*FnDecl) stmtNode()            {}

type TypeDecl struct {
	Token  token.Token
	Name   string
	Parent string
	Body   []Stmt
}

func (node *TypeDecl) At() token.Token { return node.Token }
func (*TypeDecl) stmtNode()            {}

type IfBranch struct {
	Condition Expr
	Body      []Stmt
}
type IfStmt struct {
	Token    token.Token
	Branches []IfBranch
	Else     []Stmt
}

func (node *IfStmt) At() token.Token { return node.Token }
func (*IfStmt) stmtNode()            {}

type ForStmt struct {
	Token    token.Token
	Name     string
	Iterable Expr
	Body     []Stmt
}

func (node *ForStmt) At() token.Token { return node.Token }
func (*ForStmt) stmtNode()            {}

type WhileStmt struct {
	Token     token.Token
	Condition Expr
	Body      []Stmt
}

func (node *WhileStmt) At() token.Token { return node.Token }
func (*WhileStmt) stmtNode()            {}

type ReturnStmt struct {
	Token token.Token
	Value Expr
}

func (node *ReturnStmt) At() token.Token { return node.Token }
func (*ReturnStmt) stmtNode()            {}

type BreakStmt struct{ Token token.Token }

func (node *BreakStmt) At() token.Token { return node.Token }
func (*BreakStmt) stmtNode()            {}

type ContinueStmt struct{ Token token.Token }

func (node *ContinueStmt) At() token.Token { return node.Token }
func (*ContinueStmt) stmtNode()            {}

type ImportStmt struct {
	Token  token.Token
	Module string
	Alias  string
	Names  []ImportName
}

func (node *ImportStmt) At() token.Token { return node.Token }
func (*ImportStmt) stmtNode()            {}

type ImportName struct {
	Name  string
	Alias string
}

type RaiseStmt struct {
	Token token.Token
	Value Expr
}

func (node *RaiseStmt) At() token.Token { return node.Token }
func (*RaiseStmt) stmtNode()            {}

type TryStmt struct {
	Token     token.Token
	Body      []Stmt
	CatchName string
	Catch     []Stmt
	Finally   []Stmt
}

func (node *TryStmt) At() token.Token { return node.Token }
func (*TryStmt) stmtNode()            {}

type MatchCase struct {
	Pattern Expr
	Body    []Stmt
}
type MatchStmt struct {
	Token token.Token
	Value Expr
	Cases []MatchCase
}

func (node *MatchStmt) At() token.Token { return node.Token }
func (*MatchStmt) stmtNode()            {}

type YieldStmt struct {
	Token token.Token
	Value Expr
}

func (node *YieldStmt) At() token.Token { return node.Token }
func (*YieldStmt) stmtNode()            {}

type WithStmt struct {
	Token    token.Token
	Resource Expr
	Name     string
	Body     []Stmt
}

func (node *WithStmt) At() token.Token { return node.Token }
func (*WithStmt) stmtNode()            {}
