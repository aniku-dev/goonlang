package lexer

// token impl
// change words HERE

type Type string

const (
	// types
	IDENT   Type = "IDENT"
	ILLEGAL Type = "ILLEGAL"
	EOF     Type = "EOF"

	// line treatment
	NEWLINE = "NEWLINE"
	INDENT  = "INDENT"
	DEDENT  = "DEDENT"

	// variable definition
	INTEGER = "INTEGER"
	FLOAT   = "FLOAT"
	STRING  = "STRING"
	BOOLEAN = "BOOLEAN"

	// keywords
	VARIABLE = "VARIABLE"
	FUNCTION = "FUNCTION"
	IF       = "IF"
	ELSEIF   = "ELSEIF"
	ELSE     = "ELSE"
	FOR      = "FOR"
	WHILE    = "WHILE"
	RETURN   = "RETURN"
	TRUE     = "TRUE"
	FALSE    = "FALSE"

	/*
	 * operators below
	 */

	// assignment/comparison
	ASSIGN 	 = "="
	EQ     	 = "=="
	NOT_EQ 	 = "!="
	NOT	   	 = "!"
	EQ_OVER  = ">="
	EQ_UNDER = "<="

	// math
	ADDITION    = "+"
	SUBTRACTION = "-"
	MULTIPLY    = "*"
	DIVISION    = "/"

	// syntax
	LPAREN  = "("
	RPAREN  = ")"
	LBRACK  = "["
	RBRACK  = "]"
	COMMA   = ","
	COMMENT = "#"
)

var keywords = map[string]Type{
	// declarations
	"vr": VARIABLE,
	"fn": FUNCTION,

	// flow control
	"if":    IF,
	"eif":   ELSEIF,
	"else":  ELSE,
	"for":   FOR,
	"while": WHILE,
	"ret":   RETURN,

	// literals
	"true":  TRUE,
	"false": FALSE,

	// variable types
	"int":   INTEGER,
	"str":   STRING,
	"float": FLOAT,
	"bool":  BOOLEAN,
}

func LookupIdent(word string) Type {
	if token, ok := keywords[word]; ok {
		return token
	}
	return IDENT
}
