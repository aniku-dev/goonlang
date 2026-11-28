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
	p := &Parser{name: name, tokens: tokens}
	program := &ast.Program{}
	for !p.checkKind("EOF") {
		p.skipSeparators()
		if p.checkKind("EOF") {
			break
		}
		stmt, err := p.statement()
		if err != nil {
			return nil, err
		}
		program.Statements = append(program.Statements, stmt)
		p.endStatement()
	}
	return program, nil
}

func (p *Parser) current() token.Token  { return p.tokens[p.cur] }
func (p *Parser) previous() token.Token { return p.tokens[p.cur-1] }
func (p *Parser) peek(offset int) token.Token {
	idx := p.cur + offset
	if idx >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[idx]
}
func (p *Parser) checkKind(kind string) bool { return p.current().Kind == kind }
func (p *Parser) check(text string) bool     { return p.current().Text == text }
func (p *Parser) match(text string) bool {
	if p.check(text) {
		p.cur++
		return true
	}
	return false
}
func (p *Parser) matchKind(kind string) bool {
	if p.checkKind(kind) {
		p.cur++
		return true
	}
	return false
}
func (p *Parser) expect(text, message string) (token.Token, error) {
	if p.check(text) {
		t := p.current()
		p.cur++
		return t, nil
	}
	return token.Token{}, p.errorAt(p.current(), message)
}
func (p *Parser) expectIdent(message string) (token.Token, error) {
	t := p.current()
	if t.Kind != "IDENT" || reserved[t.Text] {
		return token.Token{}, p.errorAt(t, message)
	}
	p.cur++
	return t, nil
}
func (p *Parser) errorAt(t token.Token, message string) error {
	return fmt.Errorf("%s:%d:%d: syntax error: %s", p.name, t.Line, t.Column, message)
}
func (p *Parser) skipSeparators() {
	for p.checkKind("NEWLINE") || p.check(";") {
		p.cur++
	}
}
func (p *Parser) endStatement() {
	for p.checkKind("NEWLINE") || p.check(";") {
		p.cur++
	}
}

func (p *Parser) statement() (ast.Stmt, error) {
	start := p.current()
	switch start.Text {
	case "fn":
		return p.functionDeclaration(false)
	case "async":
		p.cur++
		if _, err := p.expect("fn", "expected fn after async"); err != nil {
			return nil, err
		}
		p.cur-- // Let the shared declaration parser consume the fn token.
		return p.functionDeclaration(true)
	case "typ":
		return p.typeDeclaration()
	case "if":
		return p.ifStatement()
	case "for":
		return p.forStatement()
	case "while":
		return p.whileStatement()
	case "ret":
		p.cur++
		if p.atStatementEnd() {
			return &ast.ReturnStmt{Token: start}, nil
		}
		value, err := p.expression(0)
		return &ast.ReturnStmt{Token: start, Value: value}, err
	case "stop":
		p.cur++
		return &ast.BreakStmt{Token: start}, nil
	case "next":
		p.cur++
		return &ast.ContinueStmt{Token: start}, nil
	case "get":
		return p.importStatement()
	case "from":
		return p.fromImportStatement()
	case "raise":
		p.cur++
		value, err := p.expression(0)
		return &ast.RaiseStmt{Token: start, Value: value}, err
	case "try":
		return p.tryStatement()
	case "match":
		return p.matchStatement()
	case "yield":
		p.cur++
		var value ast.Expr
		var err error
		if !p.atStatementEnd() {
			value, err = p.expression(0)
		}
		return &ast.YieldStmt{Token: start, Value: value}, err
	case "with":
		return p.withStatement()
	case "const":
		p.cur++
		name, err := p.expectIdent("expected a name after const")
		if err != nil {
			return nil, err
		}
		if _, err = p.expect("=", "expected = after constant name"); err != nil {
			return nil, err
		}
		value, err := p.expression(0)
		return &ast.VarDecl{Token: start, Name: name.Text, Value: value, Constant: true}, err
	case "puts":
		p.cur++
		args := []ast.Argument{}
		if p.match("(") {
			if !p.check(")") {
				for {
					arg, err := p.expression(0)
					if err != nil {
						return nil, err
					}
					args = append(args, ast.Argument{Value: arg})
					if !p.match(",") {
						break
					}
				}
			}
			if _, err := p.expect(")", "expected ) after puts arguments"); err != nil {
				return nil, err
			}
		} else if !p.atStatementEnd() {
			arg, err := p.expression(0)
			if err != nil {
				return nil, err
			}
			args = append(args, ast.Argument{Value: arg})
		}
		return &ast.ExprStmt{Token: start, Expression: &ast.Call{Token: start, Callee: &ast.Name{Token: start, Value: "puts"}, Args: args}}, nil
	}

	if start.Kind == "IDENT" && !reserved[start.Text] && p.peek(1).Text == ":" {
		// Optional type annotations are accepted but not enforced in this
		// dynamic-runtime milestone. Parsing them now keeps the syntax stable.
		p.cur += 2
		for !p.check("=") && !p.check(";") && !p.check("}") && !p.checkKind("NEWLINE") && !p.checkKind("EOF") {
			p.cur++
		}
		if p.match("=") {
			value, err := p.expression(0)
			return &ast.VarDecl{Token: start, Name: start.Text, Value: value}, err
		}
		return &ast.VarDecl{Token: start, Name: start.Text}, nil
	}

	left, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if isAssignment(p.current().Text) {
		op := p.current()
		p.cur++
		value, parseErr := p.expression(0)
		return &ast.Assign{Token: op, Target: left, Op: op.Text, Value: value}, parseErr
	}
	return &ast.ExprStmt{Token: start, Expression: left}, nil
}

func (p *Parser) atStatementEnd() bool {
	return p.checkKind("NEWLINE") || p.checkKind("EOF") || p.check("}") || p.check(";")
}

func isAssignment(s string) bool {
	switch s {
	case "=", "+=", "-=", "*=", "/=":
		return true
	}
	return false
}

func (p *Parser) functionDeclaration(async bool) (ast.Stmt, error) {
	start := p.current()
	p.cur++ // fn
	name, err := p.expectIdent("expected a function name")
	if err != nil {
		return nil, err
	}
	fn, err := p.functionTail(start, name.Text, async)
	if err != nil {
		return nil, err
	}
	return &ast.FnDecl{Token: start, Function: fn}, nil
}

func (p *Parser) functionTail(start token.Token, name string, async bool) (*ast.FunctionExpr, error) {
	params, err := p.parameters()
	if err != nil {
		return nil, err
	}
	if p.match("->") {
		p.skipTypeUntil("{", "=")
	}
	fn := &ast.FunctionExpr{Token: start, Name: name, Params: params, Async: async}
	if p.match("=") {
		fn.Expression, err = p.expression(0)
		return fn, err
	}
	fn.Body, err = p.block()
	return fn, err
}

func (p *Parser) parameters() ([]ast.Parameter, error) {
	if _, err := p.expect("(", "expected ( before parameters"); err != nil {
		return nil, err
	}
	params := []ast.Parameter{}
	p.skipSeparators()
	for !p.check(")") && !p.checkKind("EOF") {
		name, err := p.expectIdent("expected a parameter name")
		if err != nil {
			return nil, err
		}
		param := ast.Parameter{Name: name.Text}
		if p.match(":") {
			p.skipTypeUntil(",", ")", "=")
		}
		if p.match("=") {
			param.Default, err = p.expression(0)
			if err != nil {
				return nil, err
			}
		}
		params = append(params, param)
		if !p.match(",") {
			break
		}
		p.skipSeparators()
	}
	if _, err := p.expect(")", "expected ) after parameters"); err != nil {
		return nil, err
	}
	return params, nil
}

func (p *Parser) skipTypeUntil(stops ...string) {
	depth := 0
	for !p.checkKind("EOF") {
		if depth == 0 {
			for _, stop := range stops {
				if p.check(stop) {
					return
				}
			}
			if p.checkKind("NEWLINE") {
				return
			}
		}
		if p.check("[") || p.check("(") {
			depth++
		}
		if p.check("]") || p.check(")") {
			if depth > 0 {
				depth--
			}
		}
		p.cur++
	}
}

func (p *Parser) typeDeclaration() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	name, err := p.expectIdent("expected a type name")
	if err != nil {
		return nil, err
	}
	parent := ""
	if p.match("<") {
		parentTok, e := p.expectIdent("expected a parent type after <")
		if e != nil {
			return nil, e
		}
		parent = parentTok.Text
	}
	body, err := p.block()
	return &ast.TypeDecl{Token: start, Name: name.Text, Parent: parent, Body: body}, err
}

func (p *Parser) block() ([]ast.Stmt, error) {
	if _, err := p.expect("{", "expected { to begin block"); err != nil {
		return nil, err
	}
	body := []ast.Stmt{}
	p.skipSeparators()
	for !p.check("}") && !p.checkKind("EOF") {
		stmt, err := p.statement()
		if err != nil {
			return nil, err
		}
		body = append(body, stmt)
		p.endStatement()
	}
	if _, err := p.expect("}", "expected } to close block"); err != nil {
		return nil, err
	}
	return body, nil
}

func (p *Parser) ifStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	condition, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	body, err := p.block()
	if err != nil {
		return nil, err
	}
	node := &ast.IfStmt{Token: start, Branches: []ast.IfBranch{{Condition: condition, Body: body}}}
	p.skipSeparators()
	for p.match("eif") {
		cond, e := p.expression(0)
		if e != nil {
			return nil, e
		}
		branch, e := p.block()
		if e != nil {
			return nil, e
		}
		node.Branches = append(node.Branches, ast.IfBranch{Condition: cond, Body: branch})
		p.skipSeparators()
	}
	if p.match("else") {
		node.Else, err = p.block()
	}
	return node, err
}

func (p *Parser) forStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	name, err := p.expectIdent("expected loop variable after for")
	if err != nil {
		return nil, err
	}
	if _, err = p.expect("in", "expected in after loop variable"); err != nil {
		return nil, err
	}
	iterable, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	body, err := p.block()
	return &ast.ForStmt{Token: start, Name: name.Text, Iterable: iterable, Body: body}, err
}

func (p *Parser) whileStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	condition, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	body, err := p.block()
	return &ast.WhileStmt{Token: start, Condition: condition, Body: body}, err
}

func (p *Parser) importPath() (string, error) {
	first, err := p.expectIdent("expected a module name")
	if err != nil {
		return "", err
	}
	parts := []string{first.Text}
	for p.match(".") {
		part, e := p.expectIdent("expected module name after .")
		if e != nil {
			return "", e
		}
		parts = append(parts, part.Text)
	}
	return strings.Join(parts, "."), nil
}

func (p *Parser) importStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	module, err := p.importPath()
	if err != nil {
		return nil, err
	}
	alias := module[strings.LastIndex(module, ".")+1:]
	if p.match("as") {
		t, e := p.expectIdent("expected import alias after as")
		if e != nil {
			return nil, e
		}
		alias = t.Text
	}
	return &ast.ImportStmt{Token: start, Module: module, Alias: alias}, nil
}

func (p *Parser) fromImportStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	module, err := p.importPath()
	if err != nil {
		return nil, err
	}
	if _, err = p.expect("get", "expected get in selective import"); err != nil {
		return nil, err
	}
	names := []ast.ImportName{}
	for {
		name, e := p.expectIdent("expected imported name")
		if e != nil {
			return nil, e
		}
		alias := name.Text
		if p.match("as") {
			t, er := p.expectIdent("expected imported alias")
			if er != nil {
				return nil, er
			}
			alias = t.Text
		}
		names = append(names, ast.ImportName{Name: name.Text, Alias: alias})
		if !p.match(",") {
			break
		}
	}
	return &ast.ImportStmt{Token: start, Module: module, Names: names}, nil
}

func (p *Parser) tryStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	body, err := p.block()
	if err != nil {
		return nil, err
	}
	node := &ast.TryStmt{Token: start, Body: body}
	p.skipSeparators()
	if p.match("catch") {
		if !p.check("{") {
			t, e := p.expectIdent("expected catch variable or { after catch")
			if e != nil {
				return nil, e
			}
			node.CatchName = t.Text
		}
		node.Catch, err = p.block()
		if err != nil {
			return nil, err
		}
		p.skipSeparators()
	}
	if p.match("final") {
		node.Finally, err = p.block()
	}
	return node, err
}

func (p *Parser) matchStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	value, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if _, err = p.expect("{", "expected { after match value"); err != nil {
		return nil, err
	}
	cases := []ast.MatchCase{}
	p.skipSeparators()
	for p.match("case") {
		var pattern ast.Expr
		if p.check("_") {
			tok := p.current()
			p.cur++
			pattern = &ast.Name{Token: tok, Value: "_"}
		} else {
			pattern, err = p.expression(0)
			if err != nil {
				return nil, err
			}
		}
		body, e := p.block()
		if e != nil {
			return nil, e
		}
		cases = append(cases, ast.MatchCase{Pattern: pattern, Body: body})
		p.skipSeparators()
	}
	if _, err = p.expect("}", "expected } after match cases"); err != nil {
		return nil, err
	}
	return &ast.MatchStmt{Token: start, Value: value, Cases: cases}, nil
}

func (p *Parser) withStatement() (ast.Stmt, error) {
	start := p.current()
	p.cur++
	resource, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	name := ""
	if p.match("as") {
		nameToken, e := p.expectIdent("expected a name after as in with statement")
		if e != nil {
			return nil, e
		}
		name = nameToken.Text
	}
	body, err := p.block()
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
func (p *Parser) expression(min int) (ast.Expr, error) {
	left, err := p.prefix()
	if err != nil {
		return nil, err
	}
	for {
		if p.check("(") {
			left, err = p.call(left)
			if err != nil {
				return nil, err
			}
			continue
		}
		if p.match(".") {
			name, e := p.expectIdent("expected property name after .")
			if e != nil {
				return nil, e
			}
			left = &ast.Property{Token: name, Object: left, Name: name.Text}
			continue
		}
		if p.match("[") {
			key, e := p.expression(0)
			if e != nil {
				return nil, e
			}
			if _, e = p.expect("]", "expected ] after index"); e != nil {
				return nil, e
			}
			left = &ast.Index{Token: p.previous(), Object: left, Key: key}
			continue
		}
		if p.checkKind("NEWLINE") || p.checkKind("EOF") || p.check("}") || p.check(")") || p.check("]") || p.check(",") || p.check(";") {
			break
		}
		op := p.current().Text
		prec := precedence(op)
		if prec == 0 || prec < min {
			break
		}
		tok := p.current()
		p.cur++
		nextMin := prec + 1
		if op == "**" {
			nextMin = prec
		}
		right, e := p.expression(nextMin)
		if e != nil {
			return nil, e
		}
		left = &ast.Binary{Token: tok, Left: left, Op: op, Right: right}
	}
	return left, nil
}

func (p *Parser) prefix() (ast.Expr, error) {
	t := p.current()
	p.cur++
	switch t.Kind {
	case "INT", "FLOAT", "STRING":
		return &ast.Literal{Token: t, Value: t.Value}, nil
	case "IDENT":
		switch t.Text {
		case "true":
			return &ast.Literal{Token: t, Value: true}, nil
		case "false":
			return &ast.Literal{Token: t, Value: false}, nil
		case "nil":
			return &ast.Literal{Token: t, Value: nil}, nil
		case "not":
			right, err := p.expression(13)
			return &ast.Unary{Token: t, Op: t.Text, Right: right}, err
		case "await":
			right, err := p.expression(13)
			return &ast.Unary{Token: t, Op: t.Text, Right: right}, err
		case "fn":
			params, err := p.parameters()
			if err != nil {
				return nil, err
			}
			fn := &ast.FunctionExpr{Token: t, Params: params}
			if p.match("=") {
				fn.Expression, err = p.expression(0)
			} else {
				fn.Body, err = p.block()
			}
			return fn, err
		case "me":
			return &ast.Name{Token: t, Value: t.Text}, nil
		case "super":
			return &ast.Name{Token: t, Value: t.Text}, nil
		default:
			if reserved[t.Text] {
				return nil, p.errorAt(t, "keyword "+t.Text+" cannot be used as a value")
			}
			return &ast.Name{Token: t, Value: t.Text}, nil
		}
	case "!", "-", "+":
		right, err := p.expression(13)
		return &ast.Unary{Token: t, Op: t.Text, Right: right}, err
	case "(":
		p.skipSeparators()
		first, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if p.match(",") {
			items := []ast.Expr{first}
			for !p.check(")") {
				item, e := p.expression(0)
				if e != nil {
					return nil, e
				}
				items = append(items, item)
				if !p.match(",") {
					break
				}
			}
			if _, err = p.expect(")", "expected ) after tuple"); err != nil {
				return nil, err
			}
			return &ast.List{Token: t, Items: items}, nil
		}
		if _, err = p.expect(")", "expected ) after expression"); err != nil {
			return nil, err
		}
		return first, nil
	case "[":
		items := []ast.Expr{}
		p.skipSeparators()
		for !p.check("]") && !p.checkKind("EOF") {
			item, err := p.expression(0)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
			if !p.match(",") {
				break
			}
			p.skipSeparators()
		}
		if _, err := p.expect("]", "expected ] after array"); err != nil {
			return nil, err
		}
		return &ast.List{Token: t, Items: items}, nil
	case "{":
		items := []ast.MapItem{}
		p.skipSeparators()
		for !p.check("}") && !p.checkKind("EOF") {
			var key ast.Expr
			if p.current().Kind == "IDENT" && p.peek(1).Text == ":" {
				name := p.current()
				p.cur++
				key = &ast.Literal{Token: name, Value: name.Text}
			} else {
				var err error
				key, err = p.expression(0)
				if err != nil {
					return nil, err
				}
			}
			if _, err := p.expect(":", "expected : between map key and value"); err != nil {
				return nil, err
			}
			value, err := p.expression(0)
			if err != nil {
				return nil, err
			}
			items = append(items, ast.MapItem{Key: key, Value: value})
			if !p.match(",") {
				break
			}
			p.skipSeparators()
		}
		if _, err := p.expect("}", "expected } after map"); err != nil {
			return nil, err
		}
		return &ast.Map{Token: t, Items: items}, nil
	default:
		return nil, p.errorAt(t, "expected an expression")
	}
}

func (p *Parser) call(callee ast.Expr) (ast.Expr, error) {
	t := p.current()
	p.cur++
	args := []ast.Argument{}
	p.skipSeparators()
	for !p.check(")") && !p.checkKind("EOF") {
		arg := ast.Argument{}
		if p.current().Kind == "IDENT" && !reserved[p.current().Text] && p.peek(1).Text == ":" {
			arg.Name = p.current().Text
			p.cur += 2
		}
		value, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		arg.Value = value
		args = append(args, arg)
		if !p.match(",") {
			break
		}
		p.skipSeparators()
	}
	if _, err := p.expect(")", "expected ) after arguments"); err != nil {
		return nil, err
	}
	return &ast.Call{Token: t, Callee: callee, Args: args}, nil
}
