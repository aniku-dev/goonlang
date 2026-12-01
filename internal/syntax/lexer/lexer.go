// Package lexer turns Goonlang source into source-located tokens. Braces are the
// only block delimiters; indentation is deliberately treated as whitespace.
package lexer

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode"

	"goonlang/internal/syntax/token"
)

type Lexer struct {
	name   string
	source []rune
	start  int
	cur    int
	line   int
	col    int
	startL int
	startC int
	out    []token.Token
}

func Lex(name, source string) ([]token.Token, error) {
	lexer := &Lexer{name: name, source: []rune(source), line: 1, col: 1}
	for !lexer.done() {
		lexer.start, lexer.startL, lexer.startC = lexer.cur, lexer.line, lexer.col
		if err := lexer.scan(); err != nil {
			return nil, err
		}
	}
	lexer.out = append(lexer.out, token.Token{Kind: "EOF", Line: lexer.line, Column: lexer.col})
	return lexer.out, nil
}

func (lexer *Lexer) done() bool { return lexer.cur >= len(lexer.source) }

func (lexer *Lexer) peek() rune {
	if lexer.done() {
		return 0
	}
	return lexer.source[lexer.cur]
}

func (lexer *Lexer) peekNext() rune {
	if lexer.cur+1 >= len(lexer.source) {
		return 0
	}
	return lexer.source[lexer.cur+1]
}

func (lexer *Lexer) advance() rune {
	runeValue := lexer.source[lexer.cur]
	lexer.cur++
	if runeValue == '\n' {
		lexer.line++
		lexer.col = 1
	} else {
		lexer.col++
	}
	return runeValue
}

func (lexer *Lexer) add(kind string, value any) {
	text := string(lexer.source[lexer.start:lexer.cur])
	lexer.out = append(lexer.out, token.Token{Kind: kind, Text: text, Value: value, Line: lexer.startL, Column: lexer.startC})
}

func (lexer *Lexer) err(message string) error {
	return fmt.Errorf("%s:%d:%d: %s", lexer.name, lexer.startL, lexer.startC, message)
}

func (lexer *Lexer) scan() error {
	runeValue := lexer.advance()
	switch {
	case runeValue == ' ' || runeValue == '\t' || runeValue == '\r':
		return nil
	case runeValue == '\n':
		lexer.add("NEWLINE", nil)
	case runeValue == '#':
		if lexer.peek() == '#' {
			lexer.advance()
			sawNewline := false
			for !lexer.done() && !(lexer.peek() == '#' && lexer.peekNext() == '#') {
				if lexer.advance() == '\n' {
					sawNewline = true
				}
			}
			if lexer.done() {
				return lexer.err("unterminated multiline comment; close it with ##")
			}
			lexer.advance()
			lexer.advance()
			if sawNewline {
				lexer.out = append(lexer.out, token.Token{Kind: "NEWLINE", Line: lexer.startL, Column: lexer.startC})
			}
		} else {
			for !lexer.done() && lexer.peek() != '\n' {
				lexer.advance()
			}
		}
	case unicode.IsLetter(runeValue) || runeValue == '_':
		for unicode.IsLetter(lexer.peek()) || unicode.IsDigit(lexer.peek()) || lexer.peek() == '_' {
			lexer.advance()
		}
		lexer.add("IDENT", nil)
	case unicode.IsDigit(runeValue):
		for unicode.IsDigit(lexer.peek()) {
			lexer.advance()
		}
		kind := "INT"
		if lexer.peek() == '.' && lexer.peekNext() != '.' && unicode.IsDigit(lexer.peekNext()) {
			kind = "FLOAT"
			lexer.advance()
			for unicode.IsDigit(lexer.peek()) {
				lexer.advance()
			}
		}
		text := string(lexer.source[lexer.start:lexer.cur])
		if kind == "INT" {
			parsedInteger, ok := new(big.Int).SetString(text, 10)
			if !ok {
				return lexer.err("invalid integer literal")
			}
			lexer.add(kind, parsedInteger)
		} else {
			parsedNumber, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return lexer.err("invalid floating-point literal")
			}
			lexer.add(kind, parsedNumber)
		}
	case runeValue == '"' || runeValue == '\'':
		if err := lexer.string(runeValue); err != nil {
			return err
		}
	case runeValue == '.':
		if lexer.peek() == '.' {
			lexer.advance()
			if lexer.peek() == '.' {
				lexer.advance()
				lexer.add("...", nil)
			} else {
				lexer.add("..", nil)
			}
		} else {
			lexer.add(".", nil)
		}
	case strings.ContainsRune("(){}[],:;?", runeValue):
		lexer.add(string(runeValue), nil)
	case runeValue == '+' || runeValue == '-' || runeValue == '*' || runeValue == '/' || runeValue == '%' || runeValue == '=' || runeValue == '!' || runeValue == '<' || runeValue == '>' || runeValue == '&' || runeValue == '|' || runeValue == '^':
		return lexer.operator(runeValue)
	default:
		return lexer.err(fmt.Sprintf("unexpected character %q", runeValue))
	}
	return nil
}

func (lexer *Lexer) string(quote rune) error {
	triple := quote == '"' && lexer.peek() == '"' && lexer.peekNext() == '"'
	if triple {
		lexer.advance()
		lexer.advance()
	}
	var builder strings.Builder
	for !lexer.done() {
		if triple && lexer.peek() == '"' && lexer.peekNext() == '"' && lexer.cur+2 < len(lexer.source) && lexer.source[lexer.cur+2] == '"' {
			lexer.advance()
			lexer.advance()
			lexer.advance()
			lexer.add("STRING", builder.String())
			return nil
		}
		if !triple && lexer.peek() == quote {
			lexer.advance()
			lexer.add("STRING", builder.String())
			return nil
		}
		ch := lexer.advance()
		if !triple && ch == '\n' {
			return lexer.err("unterminated string literal")
		}
		if ch == '\\' && !lexer.done() {
			esc := lexer.advance()
			switch esc {
			case 'n':
				builder.WriteRune('\n')
			case 'r':
				builder.WriteRune('\r')
			case 't':
				builder.WriteRune('\t')
			case '\\', '\'', '"':
				builder.WriteRune(esc)
			default:
				builder.WriteRune('\\')
				builder.WriteRune(esc)
			}
		} else {
			builder.WriteRune(ch)
		}
	}
	return lexer.err("unterminated string literal")
}

func (lexer *Lexer) operator(first rune) error {
	second := lexer.peek()
	if first == '-' && second == '>' {
		lexer.advance()
		lexer.add("->", nil)
		return nil
	}
	if second == '=' {
		lexer.advance()
		lexer.add(string([]rune{first, '='}), nil)
		return nil
	}
	if first == '*' && second == '*' {
		lexer.advance()
		lexer.add("**", nil)
		return nil
	}
	if first == '/' && second == '/' {
		lexer.advance()
		lexer.add("//", nil)
		return nil
	}
	if first == '&' && second == '&' {
		lexer.advance()
		lexer.add("&&", nil)
		return nil
	}
	if first == '|' && second == '|' {
		lexer.advance()
		lexer.add("||", nil)
		return nil
	}
	if (first == '<' && second == '<') || (first == '>' && second == '>') {
		lexer.advance()
		lexer.add(string([]rune{first, second}), nil)
		return nil
	}
	if strings.ContainsRune("+-*/%=!<>&|^", first) {
		lexer.add(string(first), nil)
		return nil
	}
	return lexer.err("invalid operator")
}
