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

	// assignment
	ASSIGN = "="
	EQ     = "=  ="
	NOT_EQ = "!"

	// math
	ADDITION    = "+"
	SUBTRACTION = "-"
	MULTIPLY    = "*"
	DIVISION    = ":"

	// syntax
	LPAREN  = "("
	RPAREN  = ")"
	LBRACK  = "["
	RBRACK  = "]"
	COMMA   = ","
	COMMENT = "#"
)

var keywords = map[string]Type{
	"vr":    VARIABLE,
	"fn":    FUNCTION,
	"if":    IF,
	"eif":   ELSEIF,
	"else":  ELSE,
	"for":   FOR,
	"while": WHILE,
	"ret":   RETURN,
	"true":  TRUE,
	"false": FALSE,
	"int":   INTEGER,
	"str":   STRING,
	"flt":   FLOAT,
	"bln":   BOOLEAN,
}

func LookupIdent(word string) Type {
	if token, ok := keywords[word]; ok {
		return token
	}
	return IDENT
}
