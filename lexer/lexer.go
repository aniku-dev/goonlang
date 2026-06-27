package lexer

// lexer impl
// EVERY TAB CONSIST OF 4 SPACE

type Lexer struct {
	input string

	position     int
	readPosition int
	ch           byte

	indentStack []int
}
