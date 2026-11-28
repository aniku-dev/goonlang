// Package token defines the small, source-located vocabulary shared by the
// lexer and parser. Keeping locations on every token makes later diagnostics
// useful without teaching every AST node how to recover its own position.
package token

type Token struct {
	Kind   string
	Text   string
	Value  any
	Line   int
	Column int
}
