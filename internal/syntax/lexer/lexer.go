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
	l := &Lexer{name: name, source: []rune(source), line: 1, col: 1}
	for !l.done() {
		l.start, l.startL, l.startC = l.cur, l.line, l.col
		if err := l.scan(); err != nil {
			return nil, err
		}
	}
	l.out = append(l.out, token.Token{Kind: "EOF", Line: l.line, Column: l.col})
	return l.out, nil
}

func (l *Lexer) done() bool { return l.cur >= len(l.source) }

func (l *Lexer) peek() rune {
	if l.done() {
		return 0
	}
	return l.source[l.cur]
}

func (l *Lexer) peekNext() rune {
	if l.cur+1 >= len(l.source) {
		return 0
	}
	return l.source[l.cur+1]
}

func (l *Lexer) advance() rune {
	r := l.source[l.cur]
	l.cur++
	if r == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return r
}

func (l *Lexer) add(kind string, value any) {
	text := string(l.source[l.start:l.cur])
	l.out = append(l.out, token.Token{Kind: kind, Text: text, Value: value, Line: l.startL, Column: l.startC})
}

func (l *Lexer) err(message string) error {
	return fmt.Errorf("%s:%d:%d: %s", l.name, l.startL, l.startC, message)
}

func (l *Lexer) scan() error {
	r := l.advance()
	switch {
	case r == ' ' || r == '\t' || r == '\r':
		return nil
	case r == '\n':
		l.add("NEWLINE", nil)
	case r == '#':
		if l.peek() == '#' {
			l.advance()
			sawNewline := false
			for !l.done() && !(l.peek() == '#' && l.peekNext() == '#') {
				if l.advance() == '\n' {
					sawNewline = true
				}
			}
			if l.done() {
				return l.err("unterminated multiline comment; close it with ##")
			}
			l.advance()
			l.advance()
			if sawNewline {
				l.out = append(l.out, token.Token{Kind: "NEWLINE", Line: l.startL, Column: l.startC})
			}
		} else {
			for !l.done() && l.peek() != '\n' {
				l.advance()
			}
		}
	case unicode.IsLetter(r) || r == '_':
		for unicode.IsLetter(l.peek()) || unicode.IsDigit(l.peek()) || l.peek() == '_' {
			l.advance()
		}
		l.add("IDENT", nil)
	case unicode.IsDigit(r):
		for unicode.IsDigit(l.peek()) {
			l.advance()
		}
		kind := "INT"
		if l.peek() == '.' && l.peekNext() != '.' && unicode.IsDigit(l.peekNext()) {
			kind = "FLOAT"
			l.advance()
			for unicode.IsDigit(l.peek()) {
				l.advance()
			}
		}
		text := string(l.source[l.start:l.cur])
		if kind == "INT" {
			v, ok := new(big.Int).SetString(text, 10)
			if !ok {
				return l.err("invalid integer literal")
			}
			l.add(kind, v)
		} else {
			v, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return l.err("invalid floating-point literal")
			}
			l.add(kind, v)
		}
	case r == '"' || r == '\'':
		if err := l.string(r); err != nil {
			return err
		}
	case r == '.':
		if l.peek() == '.' {
			l.advance()
			if l.peek() == '.' {
				l.advance()
				l.add("...", nil)
			} else {
				l.add("..", nil)
			}
		} else {
			l.add(".", nil)
		}
	case strings.ContainsRune("(){}[],:;?", r):
		l.add(string(r), nil)
	case r == '+' || r == '-' || r == '*' || r == '/' || r == '%' || r == '=' || r == '!' || r == '<' || r == '>' || r == '&' || r == '|' || r == '^':
		return l.operator(r)
	default:
		return l.err(fmt.Sprintf("unexpected character %q", r))
	}
	return nil
}

func (l *Lexer) string(quote rune) error {
	triple := quote == '"' && l.peek() == '"' && l.peekNext() == '"'
	if triple {
		l.advance()
		l.advance()
	}
	var b strings.Builder
	for !l.done() {
		if triple && l.peek() == '"' && l.peekNext() == '"' && l.cur+2 < len(l.source) && l.source[l.cur+2] == '"' {
			l.advance()
			l.advance()
			l.advance()
			l.add("STRING", b.String())
			return nil
		}
		if !triple && l.peek() == quote {
			l.advance()
			l.add("STRING", b.String())
			return nil
		}
		ch := l.advance()
		if !triple && ch == '\n' {
			return l.err("unterminated string literal")
		}
		if ch == '\\' && !l.done() {
			esc := l.advance()
			switch esc {
			case 'n':
				b.WriteRune('\n')
			case 'r':
				b.WriteRune('\r')
			case 't':
				b.WriteRune('\t')
			case '\\', '\'', '"':
				b.WriteRune(esc)
			default:
				b.WriteRune('\\')
				b.WriteRune(esc)
			}
		} else {
			b.WriteRune(ch)
		}
	}
	return l.err("unterminated string literal")
}

func (l *Lexer) operator(first rune) error {
	second := l.peek()
	if first == '-' && second == '>' {
		l.advance()
		l.add("->", nil)
		return nil
	}
	if second == '=' {
		l.advance()
		l.add(string([]rune{first, '='}), nil)
		return nil
	}
	if first == '*' && second == '*' {
		l.advance()
		l.add("**", nil)
		return nil
	}
	if first == '/' && second == '/' {
		l.advance()
		l.add("//", nil)
		return nil
	}
	if first == '&' && second == '&' {
		l.advance()
		l.add("&&", nil)
		return nil
	}
	if first == '|' && second == '|' {
		l.advance()
		l.add("||", nil)
		return nil
	}
	if (first == '<' && second == '<') || (first == '>' && second == '>') {
		l.advance()
		l.add(string([]rune{first, second}), nil)
		return nil
	}
	if strings.ContainsRune("+-*/%=!<>&|^", first) {
		l.add(string(first), nil)
		return nil
	}
	return l.err("invalid operator")
}
