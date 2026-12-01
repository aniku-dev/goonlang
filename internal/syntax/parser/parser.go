// Package parser implements Goonlang's brace-based grammar with a Pratt expression
// parser. This keeps precedence rules explicit while making new operators and
// syntax forms relatively local changes.
package parser

import (
	"fmt"
	"strings"

	"goonlang/internal/syntax/ast"
	"goonlang/internal/syntax/token"
)

var reserved = map[string]bool{
	"fn": true, "ret": true, "if": true, "else": true, "eif": true,
	"for": true, "while": true, "in": true, "stop": true, "next": true,
	"typ": true, "me": true, "super": true, "get": true, "from": true,
	"as": true, "try": true, "catch": true, "final": true, "raise": true,
	"async": true, "await": true, "yield": true, "match": true, "case": true,
	"with": true, "true": true, "false": true, "nil": true,
	"and": true, "or": true, "not": true, "const": true,
}

type Parser struct {
	name   string
	tokens []token.Token
	cur    int
}

func Parse(name string, tokens []token.Token) (*ast.Program, error) {
	parser := &Parser{name: name, tokens: tokens}
	program := &ast.Program{}
	for !parser.checkKind("EOF") {
		parser.skipSeparators()
		if parser.checkKind("EOF") {
			break
		}
		stmt, err := parser.statement()
		if err != nil {
			return nil, err
		}
		program.Statements = append(program.Statements, stmt)
		parser.endStatement()
	}
	return program, nil
}

func (parser *Parser) current() token.Token  { return parser.tokens[parser.cur] }
func (parser *Parser) previous() token.Token { return parser.tokens[parser.cur-1] }
func (parser *Parser) peek(offset int) token.Token {
	idx := parser.cur + offset
	if idx >= len(parser.tokens) {
		return parser.tokens[len(parser.tokens)-1]
	}
	return parser.tokens[idx]
}
func (parser *Parser) checkKind(kind string) bool { return parser.current().Kind == kind }
func (parser *Parser) check(text string) bool     { return parser.current().Text == text }
func (parser *Parser) match(text string) bool {
	if parser.check(text) {
		parser.cur++
		return true
	}
	return false
}
func (parser *Parser) matchKind(kind string) bool {
	if parser.checkKind(kind) {
		parser.cur++
		return true
	}
	return false
}
func (parser *Parser) expect(text, message string) (token.Token, error) {
	if parser.check(text) {
		currentToken := parser.current()
		parser.cur++
		return currentToken, nil
	}
	return token.Token{}, parser.errorAt(parser.current(), message)
}
func (parser *Parser) expectIdent(message string) (token.Token, error) {
	currentToken := parser.current()
	if currentToken.Kind != "IDENT" || reserved[currentToken.Text] {
		return token.Token{}, parser.errorAt(currentToken, message)
	}
	parser.cur++
	return currentToken, nil
}
func (parser *Parser) errorAt(sourceToken token.Token, message string) error {
	return fmt.Errorf("%s:%d:%d: syntax error: %s", parser.name, sourceToken.Line, sourceToken.Column, message)
}
func (parser *Parser) skipSeparators() {
	for parser.checkKind("NEWLINE") || parser.check(";") {
		parser.cur++
	}
}
func (parser *Parser) endStatement() {
	for parser.checkKind("NEWLINE") || parser.check(";") {
		parser.cur++
	}
}

func (parser *Parser) statement() (ast.Stmt, error) {
	start := parser.current()
	switch start.Text {
	case "fn":
		return parser.functionDeclaration(false)
	case "async":
		parser.cur++
		if _, err := parser.expect("fn", "expected fn after async"); err != nil {
			return nil, err
		}
		parser.cur-- // Let the shared declaration parser consume the fn token.
		return parser.functionDeclaration(true)
	case "typ":
		return parser.typeDeclaration()
	case "if":
		return parser.ifStatement()
	case "for":
		return parser.forStatement()
	case "while":
		return parser.whileStatement()
	case "ret":
		parser.cur++
		if parser.atStatementEnd() {
			return &ast.ReturnStmt{Token: start}, nil
		}
		value, err := parser.expression(0)
		return &ast.ReturnStmt{Token: start, Value: value}, err
	case "stop":
		parser.cur++
		return &ast.BreakStmt{Token: start}, nil
	case "next":
		parser.cur++
		return &ast.ContinueStmt{Token: start}, nil
	case "get":
		return parser.importStatement()
	case "from":
		return parser.fromImportStatement()
	case "raise":
		parser.cur++
		value, err := parser.expression(0)
		return &ast.RaiseStmt{Token: start, Value: value}, err
	case "try":
		return parser.tryStatement()
	case "match":
		return parser.matchStatement()
	case "yield":
		parser.cur++
		var value ast.Expr
		var err error
		if !parser.atStatementEnd() {
			value, err = parser.expression(0)
		}
		return &ast.YieldStmt{Token: start, Value: value}, err
	case "with":
		return parser.withStatement()
	case "const":
		parser.cur++
		name, err := parser.expectIdent("expected a name after const")
		if err != nil {
			return nil, err
		}
		if _, err = parser.expect("=", "expected = after constant name"); err != nil {
			return nil, err
		}
		value, err := parser.expression(0)
		return &ast.VarDecl{Token: start, Name: name.Text, Value: value, Constant: true}, err
	case "puts":
		parser.cur++
		args := []ast.Argument{}
		if parser.match("(") {
			if !parser.check(")") {
				for {
					arg, err := parser.expression(0)
					if err != nil {
						return nil, err
					}
					args = append(args, ast.Argument{Value: arg})
					if !parser.match(",") {
						break
					}
				}
			}
			if _, err := parser.expect(")", "expected ) after puts arguments"); err != nil {
				return nil, err
			}
		} else if !parser.atStatementEnd() {
			arg, err := parser.expression(0)
			if err != nil {
				return nil, err
			}
			args = append(args, ast.Argument{Value: arg})
		}
		return &ast.ExprStmt{Token: start, Expression: &ast.Call{Token: start, Callee: &ast.Name{Token: start, Value: "puts"}, Args: args}}, nil
	}

	if start.Kind == "IDENT" && !reserved[start.Text] && parser.peek(1).Text == ":" {
		// Optional type annotations are accepted but not enforced in this
		// dynamic-runtime milestone. Parsing them now keeps the syntax stable.
		parser.cur += 2
		for !parser.check("=") && !parser.check(";") && !parser.check("}") && !parser.checkKind("NEWLINE") && !parser.checkKind("EOF") {
			parser.cur++
		}
		if parser.match("=") {
			value, err := parser.expression(0)
			return &ast.VarDecl{Token: start, Name: start.Text, Value: value}, err
		}
		return &ast.VarDecl{Token: start, Name: start.Text}, nil
	}

	left, err := parser.expression(0)
	if err != nil {
		return nil, err
	}
	if isAssignment(parser.current().Text) {
		op := parser.current()
		parser.cur++
		value, parseErr := parser.expression(0)
		return &ast.Assign{Token: op, Target: left, Op: op.Text, Value: value}, parseErr
	}
	return &ast.ExprStmt{Token: start, Expression: left}, nil
}

func (parser *Parser) atStatementEnd() bool {
	return parser.checkKind("NEWLINE") || parser.checkKind("EOF") || parser.check("}") || parser.check(";")
}

func isAssignment(operator string) bool {
	switch operator {
	case "=", "+=", "-=", "*=", "/=":
		return true
	}
	return false
}

func (parser *Parser) functionDeclaration(async bool) (ast.Stmt, error) {
	start := parser.current()
	parser.cur++ // fn
	name, err := parser.expectIdent("expected a function name")
	if err != nil {
		return nil, err
	}
	fn, err := parser.functionTail(start, name.Text, async)
	if err != nil {
		return nil, err
	}
	return &ast.FnDecl{Token: start, Function: fn}, nil
}

func (parser *Parser) functionTail(start token.Token, name string, async bool) (*ast.FunctionExpr, error) {
	params, err := parser.parameters()
	if err != nil {
		return nil, err
	}
	if parser.match("->") {
		parser.skipTypeUntil("{", "=")
	}
	fn := &ast.FunctionExpr{Token: start, Name: name, Params: params, Async: async}
	if parser.match("=") {
		fn.Expression, err = parser.expression(0)
		return fn, err
	}
	fn.Body, err = parser.block()
	return fn, err
}

func (parser *Parser) parameters() ([]ast.Parameter, error) {
	if _, err := parser.expect("(", "expected ( before parameters"); err != nil {
		return nil, err
	}
	params := []ast.Parameter{}
	parser.skipSeparators()
	for !parser.check(")") && !parser.checkKind("EOF") {
		name, err := parser.expectIdent("expected a parameter name")
		if err != nil {
			return nil, err
		}
		param := ast.Parameter{Name: name.Text}
		if parser.match(":") {
			parser.skipTypeUntil(",", ")", "=")
		}
		if parser.match("=") {
			param.Default, err = parser.expression(0)
			if err != nil {
				return nil, err
			}
		}
		params = append(params, param)
		if !parser.match(",") {
			break
		}
		parser.skipSeparators()
	}
	if _, err := parser.expect(")", "expected ) after parameters"); err != nil {
		return nil, err
	}
	return params, nil
}

func (parser *Parser) skipTypeUntil(stops ...string) {
	depth := 0
	for !parser.checkKind("EOF") {
		if depth == 0 {
			for _, stop := range stops {
				if parser.check(stop) {
					return
				}
			}
			if parser.checkKind("NEWLINE") {
				return
			}
		}
		if parser.check("[") || parser.check("(") {
			depth++
		}
		if parser.check("]") || parser.check(")") {
			if depth > 0 {
				depth--
			}
		}
		parser.cur++
	}
}

func (parser *Parser) typeDeclaration() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	name, err := parser.expectIdent("expected a type name")
	if err != nil {
		return nil, err
	}
	parent := ""
	if parser.match("<") {
		parentTok, err := parser.expectIdent("expected a parent type after <")
		if err != nil {
			return nil, err
		}
		parent = parentTok.Text
	}
	body, err := parser.block()
	return &ast.TypeDecl{Token: start, Name: name.Text, Parent: parent, Body: body}, err
}

func (parser *Parser) block() ([]ast.Stmt, error) {
	if _, err := parser.expect("{", "expected { to begin block"); err != nil {
		return nil, err
	}
	body := []ast.Stmt{}
	parser.skipSeparators()
	for !parser.check("}") && !parser.checkKind("EOF") {
		stmt, err := parser.statement()
		if err != nil {
			return nil, err
		}
		body = append(body, stmt)
		parser.endStatement()
	}
	if _, err := parser.expect("}", "expected } to close block"); err != nil {
		return nil, err
	}
	return body, nil
}

func (parser *Parser) ifStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	condition, err := parser.expression(0)
	if err != nil {
		return nil, err
	}
	body, err := parser.block()
	if err != nil {
		return nil, err
	}
	node := &ast.IfStmt{Token: start, Branches: []ast.IfBranch{{Condition: condition, Body: body}}}
	parser.skipSeparators()
	for parser.match("eif") {
		cond, err := parser.expression(0)
		if err != nil {
			return nil, err
		}
		branch, err := parser.block()
		if err != nil {
			return nil, err
		}
		node.Branches = append(node.Branches, ast.IfBranch{Condition: cond, Body: branch})
		parser.skipSeparators()
	}
	if parser.match("else") {
		node.Else, err = parser.block()
	}
	return node, err
}

func (parser *Parser) forStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	name, err := parser.expectIdent("expected loop variable after for")
	if err != nil {
		return nil, err
	}
	if _, err = parser.expect("in", "expected in after loop variable"); err != nil {
		return nil, err
	}
	iterable, err := parser.expression(0)
	if err != nil {
		return nil, err
	}
	body, err := parser.block()
	return &ast.ForStmt{Token: start, Name: name.Text, Iterable: iterable, Body: body}, err
}

func (parser *Parser) whileStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	condition, err := parser.expression(0)
	if err != nil {
		return nil, err
	}
	body, err := parser.block()
	return &ast.WhileStmt{Token: start, Condition: condition, Body: body}, err
}

func (parser *Parser) importPath() (string, error) {
	first, err := parser.expectIdent("expected a module name")
	if err != nil {
		return "", err
	}
	parts := []string{first.Text}
	for parser.match(".") {
		part, err := parser.expectIdent("expected module name after .")
		if err != nil {
			return "", err
		}
		parts = append(parts, part.Text)
	}
	return strings.Join(parts, "."), nil
}

func (parser *Parser) importStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	module, err := parser.importPath()
	if err != nil {
		return nil, err
	}
	alias := module[strings.LastIndex(module, ".")+1:]
	if parser.match("as") {
		currentToken, err := parser.expectIdent("expected import alias after as")
		if err != nil {
			return nil, err
		}
		alias = currentToken.Text
	}
	return &ast.ImportStmt{Token: start, Module: module, Alias: alias}, nil
}

func (parser *Parser) fromImportStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	module, err := parser.importPath()
	if err != nil {
		return nil, err
	}
	if _, err = parser.expect("get", "expected get in selective import"); err != nil {
		return nil, err
	}
	names := []ast.ImportName{}
	for {
		name, err := parser.expectIdent("expected imported name")
		if err != nil {
			return nil, err
		}
		alias := name.Text
		if parser.match("as") {
			currentToken, er := parser.expectIdent("expected imported alias")
			if er != nil {
				return nil, er
			}
			alias = currentToken.Text
		}
		names = append(names, ast.ImportName{Name: name.Text, Alias: alias})
		if !parser.match(",") {
			break
		}
	}
	return &ast.ImportStmt{Token: start, Module: module, Names: names}, nil
}

func (parser *Parser) tryStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	body, err := parser.block()
	if err != nil {
		return nil, err
	}
	node := &ast.TryStmt{Token: start, Body: body}
	parser.skipSeparators()
	if parser.match("catch") {
		if !parser.check("{") {
			currentToken, err := parser.expectIdent("expected catch variable or { after catch")
			if err != nil {
				return nil, err
			}
			node.CatchName = currentToken.Text
		}
		node.Catch, err = parser.block()
		if err != nil {
			return nil, err
		}
		parser.skipSeparators()
	}
	if parser.match("final") {
		node.Finally, err = parser.block()
	}
	return node, err
}

func (parser *Parser) matchStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	value, err := parser.expression(0)
	if err != nil {
		return nil, err
	}
	if _, err = parser.expect("{", "expected { after match value"); err != nil {
		return nil, err
	}
	cases := []ast.MatchCase{}
	parser.skipSeparators()
	for parser.match("case") {
		var pattern ast.Expr
		if parser.check("_") {
			tok := parser.current()
			parser.cur++
			pattern = &ast.Name{Token: tok, Value: "_"}
		} else {
			pattern, err = parser.expression(0)
			if err != nil {
				return nil, err
			}
		}
		body, err := parser.block()
		if err != nil {
			return nil, err
		}
		cases = append(cases, ast.MatchCase{Pattern: pattern, Body: body})
		parser.skipSeparators()
	}
	if _, err = parser.expect("}", "expected } after match cases"); err != nil {
		return nil, err
	}
	return &ast.MatchStmt{Token: start, Value: value, Cases: cases}, nil
}

func (parser *Parser) withStatement() (ast.Stmt, error) {
	start := parser.current()
	parser.cur++
	resource, err := parser.expression(0)
	if err != nil {
		return nil, err
	}
	name := ""
	if parser.match("as") {
		nameToken, err := parser.expectIdent("expected a name after as in with statement")
		if err != nil {
			return nil, err
		}
		name = nameToken.Text
	}
	body, err := parser.block()
	return &ast.WithStmt{Token: start, Resource: resource, Name: name, Body: body}, err
}

func precedence(op string) int {
	switch op {
	case "or", "||":
		return 1
	case "and", "&&":
		return 2
	case "==", "ne":
		return 3
	case "<", "<=", ">", ">=", "in":
		return 4
	case "..", "...":
		return 5
	case "|":
		return 6
	case "^":
		return 7
	case "&":
		return 8
	case "<<", ">>":
		return 9
	case "+", "-":
		return 10
	case "*", "/", "//", "%":
		return 11
	case "**":
		return 12
	}
	return 0
}

// expression parses operators by binding power. Postfix calls and member/index
// access bind first; the table above is the one place to change infix order.
func (parser *Parser) expression(min int) (ast.Expr, error) {
	left, err := parser.prefix()
	if err != nil {
		return nil, err
	}
	for {
		if parser.check("(") {
			left, err = parser.call(left)
			if err != nil {
				return nil, err
			}
			continue
		}
		if parser.match(".") {
			name, err := parser.expectIdent("expected property name after .")
			if err != nil {
				return nil, err
			}
			left = &ast.Property{Token: name, Object: left, Name: name.Text}
			continue
		}
		if parser.match("[") {
			key, err := parser.expression(0)
			if err != nil {
				return nil, err
			}
			if _, err = parser.expect("]", "expected ] after index"); err != nil {
				return nil, err
			}
			left = &ast.Index{Token: parser.previous(), Object: left, Key: key}
			continue
		}
		if parser.checkKind("NEWLINE") || parser.checkKind("EOF") || parser.check("}") || parser.check(")") || parser.check("]") || parser.check(",") || parser.check(";") {
			break
		}
		op := parser.current().Text
		prec := precedence(op)
		if prec == 0 || prec < min {
			break
		}
		tok := parser.current()
		parser.cur++
		nextMin := prec + 1
		if op == "**" {
			nextMin = prec
		}
		right, err := parser.expression(nextMin)
		if err != nil {
			return nil, err
		}
		left = &ast.Binary{Token: tok, Left: left, Op: op, Right: right}
	}
	return left, nil
}

func (parser *Parser) prefix() (ast.Expr, error) {
	currentToken := parser.current()
	parser.cur++
	switch currentToken.Kind {
	case "INT", "FLOAT", "STRING":
		return &ast.Literal{Token: currentToken, Value: currentToken.Value}, nil
	case "IDENT":
		switch currentToken.Text {
		case "true":
			return &ast.Literal{Token: currentToken, Value: true}, nil
		case "false":
			return &ast.Literal{Token: currentToken, Value: false}, nil
		case "nil":
			return &ast.Literal{Token: currentToken, Value: nil}, nil
		case "not":
			right, err := parser.expression(13)
			return &ast.Unary{Token: currentToken, Op: currentToken.Text, Right: right}, err
		case "await":
			right, err := parser.expression(13)
			return &ast.Unary{Token: currentToken, Op: currentToken.Text, Right: right}, err
		case "fn":
			params, err := parser.parameters()
			if err != nil {
				return nil, err
			}
			fn := &ast.FunctionExpr{Token: currentToken, Params: params}
			if parser.match("=") {
				fn.Expression, err = parser.expression(0)
			} else {
				fn.Body, err = parser.block()
			}
			return fn, err
		case "me":
			return &ast.Name{Token: currentToken, Value: currentToken.Text}, nil
		case "super":
			return &ast.Name{Token: currentToken, Value: currentToken.Text}, nil
		default:
			if reserved[currentToken.Text] {
				return nil, parser.errorAt(currentToken, "keyword "+currentToken.Text+" cannot be used as a value")
			}
			return &ast.Name{Token: currentToken, Value: currentToken.Text}, nil
		}
	case "!", "-", "+":
		right, err := parser.expression(13)
		return &ast.Unary{Token: currentToken, Op: currentToken.Text, Right: right}, err
	case "(":
		parser.skipSeparators()
		first, err := parser.expression(0)
		if err != nil {
			return nil, err
		}
		if parser.match(",") {
			items := []ast.Expr{first}
			for !parser.check(")") {
				item, err := parser.expression(0)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
				if !parser.match(",") {
					break
				}
			}
			if _, err = parser.expect(")", "expected ) after tuple"); err != nil {
				return nil, err
			}
			return &ast.List{Token: currentToken, Items: items}, nil
		}
		if _, err = parser.expect(")", "expected ) after expression"); err != nil {
			return nil, err
		}
		return first, nil
	case "[":
		items := []ast.Expr{}
		parser.skipSeparators()
		for !parser.check("]") && !parser.checkKind("EOF") {
			item, err := parser.expression(0)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
			if !parser.match(",") {
				break
			}
			parser.skipSeparators()
		}
		if _, err := parser.expect("]", "expected ] after array"); err != nil {
			return nil, err
		}
		return &ast.List{Token: currentToken, Items: items}, nil
	case "{":
		items := []ast.MapItem{}
		parser.skipSeparators()
		for !parser.check("}") && !parser.checkKind("EOF") {
			var key ast.Expr
			if parser.current().Kind == "IDENT" && parser.peek(1).Text == ":" {
				name := parser.current()
				parser.cur++
				key = &ast.Literal{Token: name, Value: name.Text}
			} else {
				var err error
				key, err = parser.expression(0)
				if err != nil {
					return nil, err
				}
			}
			if _, err := parser.expect(":", "expected : between map key and value"); err != nil {
				return nil, err
			}
			value, err := parser.expression(0)
			if err != nil {
				return nil, err
			}
			items = append(items, ast.MapItem{Key: key, Value: value})
			if !parser.match(",") {
				break
			}
			parser.skipSeparators()
		}
		if _, err := parser.expect("}", "expected } after map"); err != nil {
			return nil, err
		}
		return &ast.Map{Token: currentToken, Items: items}, nil
	default:
		return nil, parser.errorAt(currentToken, "expected an expression")
	}
}

func (parser *Parser) call(callee ast.Expr) (ast.Expr, error) {
	currentToken := parser.current()
	parser.cur++
	args := []ast.Argument{}
	parser.skipSeparators()
	for !parser.check(")") && !parser.checkKind("EOF") {
		arg := ast.Argument{}
		if parser.current().Kind == "IDENT" && !reserved[parser.current().Text] && parser.peek(1).Text == ":" {
			arg.Name = parser.current().Text
			parser.cur += 2
		}
		value, err := parser.expression(0)
		if err != nil {
			return nil, err
		}
		arg.Value = value
		args = append(args, arg)
		if !parser.match(",") {
			break
		}
		parser.skipSeparators()
	}
	if _, err := parser.expect(")", "expected ) after arguments"); err != nil {
		return nil, err
	}
	return &ast.Call{Token: currentToken, Callee: callee, Args: args}, nil
}
