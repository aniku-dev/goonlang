package runtime

import (
	"bufio"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"goonlang/internal/syntax/ast"
	"goonlang/internal/syntax/lexer"
	"goonlang/internal/syntax/parser"
	"goonlang/internal/syntax/token"
)

type moduleRecord struct {
	Module  *Module
	Env     *Environment
	Loading bool
}

type Interpreter struct {
	Out io.Writer
	Err io.Writer
	// Input is the stream read by the built-in gets() function.
	Input io.Reader
	// inputReader stays buffered across calls so piped input lines are not lost.
	inputReader   *bufio.Reader
	RootDir       string
	Globals       *Environment
	modules       map[string]*moduleRecord
	stdModules    map[string]*Module
	loopDepth     int
	yieldStack    [][]Value
	httpMu        sync.Mutex
	functionDepth int
}

func New(out, errOut io.Writer, entry string) *Interpreter {
	root := "."
	if entry != "" {
		abs, err := filepath.Abs(entry)
		if err == nil {
			root = filepath.Dir(abs)
		}
	}
	interpreter := &Interpreter{Out: out, Err: errOut, Input: os.Stdin, RootDir: root, modules: map[string]*moduleRecord{}, stdModules: map[string]*Module{}}
	interpreter.Globals = NewEnvironment(nil, "")
	interpreter.installBuiltins()
	interpreter.installStandardModules()
	return interpreter
}

func (interpreter *Interpreter) RunFile(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	source, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", path, err)
	}
	if interpreter.RootDir == "." {
		interpreter.RootDir = filepath.Dir(abs)
	}
	env := NewEnvironment(interpreter.Globals, abs)
	_, err = interpreter.RunSource(abs, string(source), env)
	return err
}

func (interpreter *Interpreter) RunSource(name, source string, env *Environment) (Value, error) {
	tokens, err := lexer.Lex(name, source)
	if err != nil {
		return nil, err
	}
	program, err := parser.Parse(name, tokens)
	if err != nil {
		return nil, err
	}
	return interpreter.execute(program.Statements, env)
}

func (interpreter *Interpreter) execute(statements []ast.Stmt, env *Environment) (Value, error) {
	var result Value
	for _, stmt := range statements {
		value, err := interpreter.executeStatement(stmt, env)
		if err != nil {
			return nil, err
		}
		result = value
	}
	return result, nil
}

func (interpreter *Interpreter) scoped(statements []ast.Stmt, parent *Environment) (Value, error) {
	return interpreter.execute(statements, NewEnvironment(parent, parent.ModulePath))
}

// executeStatement is the AST-to-runtime boundary. Keeping statement behavior
// in one visitor makes control-flow signals and source-aware errors consistent
// across top-level code, functions, modules, and nested blocks.
func (interpreter *Interpreter) executeStatement(stmt ast.Stmt, env *Environment) (Value, error) {
	switch statementNode := stmt.(type) {
	case *ast.ExprStmt:
		return interpreter.evaluate(statementNode.Expression, env)
	case *ast.VarDecl:
		var value Value
		if statementNode.Value != nil {
			var err error
			value, err = interpreter.evaluate(statementNode.Value, env)
			if err != nil {
				return nil, err
			}
		}
		if statementNode.Constant {
			if _, exists := env.Values[statementNode.Name]; exists {
				return nil, runtimeErr(statementNode.Token, "constant "+statementNode.Name+" is already defined in this scope")
			}
		}
		env.Define(statementNode.Name, value, statementNode.Constant)
		return value, nil
	case *ast.Assign:
		value, err := interpreter.evaluate(statementNode.Value, env)
		if err != nil {
			return nil, err
		}
		if statementNode.Op != "=" {
			old, err := interpreter.evaluate(statementNode.Target, env)
			if err != nil {
				return nil, err
			}
			value, err = applyBinary(statementNode.Token, old, statementNode.Op[:1], value)
			if err != nil {
				return nil, err
			}
		}
		if err = interpreter.assign(statementNode.Target, value, env, statementNode.Token); err != nil {
			return nil, err
		}
		return value, nil
	case *ast.FnDecl:
		fn := interpreter.makeFunction(statementNode.Function, env)
		env.Define(statementNode.Function.Name, fn, false)
		return fn, nil
	case *ast.TypeDecl:
		class := &GoonlangClass{Name: statementNode.Name, Fields: map[string]Value{}, Methods: map[string]*Function{}}
		if statementNode.Parent != "" {
			parentValue, ok := env.Get(statementNode.Parent)
			if !ok {
				return nil, runtimeErr(statementNode.Token, "unknown parent type "+statementNode.Parent)
			}
			parent, ok := parentValue.(*GoonlangClass)
			if !ok {
				return nil, runtimeErr(statementNode.Token, statementNode.Parent+" is not a type")
			}
			class.Parent = parent
		}
		if class.Parent != nil {
			for key, value := range class.Parent.Fields {
				class.Fields[key] = cloneDefault(value)
			}
		}
		for _, member := range statementNode.Body {
			switch typedMember := member.(type) {
			case *ast.Assign:
				name, ok := typedMember.Target.(*ast.Name)
				if !ok || typedMember.Op != "=" {
					return nil, runtimeErr(typedMember.Token, "type fields must use name = value")
				}
				value, err := interpreter.evaluate(typedMember.Value, env)
				if err != nil {
					return nil, err
				}
				class.Fields[name.Value] = value
			case *ast.FnDecl:
				class.Methods[typedMember.Function.Name] = interpreter.makeFunction(typedMember.Function, env)
			case *ast.VarDecl:
				var value Value
				if typedMember.Value != nil {
					var err error
					value, err = interpreter.evaluate(typedMember.Value, env)
					if err != nil {
						return nil, err
					}
				}
				class.Fields[typedMember.Name] = value
			default:
				return nil, runtimeErr(member.At(), "only fields and functions are allowed directly inside a type")
			}
		}
		env.Define(statementNode.Name, class, false)
		return class, nil
	case *ast.IfStmt:
		for _, branch := range statementNode.Branches {
			condition, err := interpreter.evaluate(branch.Condition, env)
			if err != nil {
				return nil, err
			}
			ok, err := truth(condition, branch.Condition.At())
			if err != nil {
				return nil, err
			}
			if ok {
				return interpreter.scoped(branch.Body, env)
			}
		}
		if statementNode.Else != nil {
			return interpreter.scoped(statementNode.Else, env)
		}
		return nil, nil
	case *ast.ForStmt:
		iterable, err := interpreter.evaluate(statementNode.Iterable, env)
		if err != nil {
			return nil, err
		}
		items, err := iterableValues(iterable, statementNode.Token)
		if err != nil {
			return nil, err
		}
		var last Value
		for _, item := range items {
			loopEnv := NewEnvironment(env, env.ModulePath)
			loopEnv.Define(statementNode.Name, item, false)
			interpreter.loopDepth++
			last, err = interpreter.execute(statementNode.Body, loopEnv)
			interpreter.loopDepth--
			if err != nil {
				if _, ok := err.(ContinueSignal); ok {
					continue
				}
				if _, ok := err.(BreakSignal); ok {
					break
				}
				return nil, err
			}
		}
		return last, nil
	case *ast.WhileStmt:
		var last Value
		for {
			condition, err := interpreter.evaluate(statementNode.Condition, env)
			if err != nil {
				return nil, err
			}
			ok, err := truth(condition, statementNode.Condition.At())
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			interpreter.loopDepth++
			last, err = interpreter.execute(statementNode.Body, NewEnvironment(env, env.ModulePath))
			interpreter.loopDepth--
			if err != nil {
				if _, ok := err.(ContinueSignal); ok {
					continue
				}
				if _, ok := err.(BreakSignal); ok {
					break
				}
				return nil, err
			}
		}
		return last, nil
	case *ast.ReturnStmt:
		if interpreter.functionDepth == 0 {
			return nil, runtimeErr(statementNode.Token, "ret can only be used inside a function")
		}
		var value Value
		var err error
		if statementNode.Value != nil {
			value, err = interpreter.evaluate(statementNode.Value, env)
		}
		if err != nil {
			return nil, err
		}
		return nil, ReturnSignal{Value: value}
	case *ast.BreakStmt:
		if interpreter.loopDepth == 0 {
			return nil, runtimeErr(statementNode.Token, "stop can only be used inside a loop")
		}
		return nil, BreakSignal{}
	case *ast.ContinueStmt:
		if interpreter.loopDepth == 0 {
			return nil, runtimeErr(statementNode.Token, "next can only be used inside a loop")
		}
		return nil, ContinueSignal{}
	case *ast.YieldStmt:
		if len(interpreter.yieldStack) == 0 || interpreter.yieldStack[len(interpreter.yieldStack)-1] == nil {
			return nil, runtimeErr(statementNode.Token, "yield can only be used inside a generator function")
		}
		var value Value
		if statementNode.Value != nil {
			var err error
			value, err = interpreter.evaluate(statementNode.Value, env)
			if err != nil {
				return nil, err
			}
		}
		last := len(interpreter.yieldStack) - 1
		interpreter.yieldStack[last] = append(interpreter.yieldStack[last], value)
		return nil, nil
	case *ast.WithStmt:
		resource, err := interpreter.evaluate(statementNode.Resource, env)
		if err != nil {
			return nil, err
		}
		enter, err := getProperty(interpreter, resource, "enter", statementNode.Token)
		if err != nil {
			return nil, runtimeErr(statementNode.Token, "with value must provide enter() and exit(error) methods")
		}
		entered, err := interpreter.call(enter, nil, nil, statementNode.Token)
		if err != nil {
			return nil, err
		}
		if entered == nil {
			entered = resource
		}
		withEnv := NewEnvironment(env, env.ModulePath)
		if statementNode.Name != "" {
			withEnv.Define(statementNode.Name, entered, false)
		}
		value, pending := interpreter.execute(statementNode.Body, withEnv)
		exit, exitErr := getProperty(interpreter, resource, "exit", statementNode.Token)
		if exitErr != nil {
			return nil, runtimeErr(statementNode.Token, "with value must provide enter() and exit(error) methods")
		}
		var errorValue Value
		if pending != nil {
			errorValue = pending.Error()
		}
		suppress, exitErr := interpreter.call(exit, []Value{errorValue}, nil, statementNode.Token)
		if exitErr != nil {
			return nil, exitErr
		}
		if pending != nil {
			if ok, isBool := suppress.(bool); isBool && ok {
				if _, isReturn := pending.(ReturnSignal); !isReturn {
					if _, isBreak := pending.(BreakSignal); !isBreak {
						if _, isContinue := pending.(ContinueSignal); !isContinue {
							pending = nil
						}
					}
				}
			}
		}
		return value, pending
	case *ast.ImportStmt:
		module, err := interpreter.importModule(statementNode.Module, env, statementNode.Token)
		if err != nil {
			return nil, err
		}
		if len(statementNode.Names) == 0 {
			env.Define(statementNode.Alias, module, false)
			return module, nil
		}
		for _, imported := range statementNode.Names {
			if strings.HasPrefix(imported.Name, "_") {
				return nil, runtimeErr(statementNode.Token, "module names beginning with _ are private")
			}
			value, ok := module.Values[imported.Name]
			if !ok {
				return nil, runtimeErr(statementNode.Token, fmt.Sprintf("module %s has no exported name %s", statementNode.Module, imported.Name))
			}
			env.Define(imported.Alias, value, false)
		}
		return nil, nil
	case *ast.RaiseStmt:
		value, err := interpreter.evaluate(statementNode.Value, env)
		if err != nil {
			return nil, err
		}
		return nil, runtimeErr(statementNode.Token, display(value))
	case *ast.TryStmt:
		value, pending := interpreter.execute(statementNode.Body, NewEnvironment(env, env.ModulePath))
		if pending != nil && statementNode.Catch != nil {
			if _, signal := pending.(ReturnSignal); !signal {
				if _, signal = pending.(BreakSignal); !signal {
					if _, signal = pending.(ContinueSignal); !signal {
						catchEnv := NewEnvironment(env, env.ModulePath)
						if statementNode.CatchName != "" {
							catchEnv.Define(statementNode.CatchName, map[string]Value{"message": pending.Error(), "type": "Error"}, false)
						}
						value, pending = interpreter.execute(statementNode.Catch, catchEnv)
					}
				}
			}
		}
		if statementNode.Finally != nil {
			_, finalErr := interpreter.execute(statementNode.Finally, NewEnvironment(env, env.ModulePath))
			if finalErr != nil {
				return nil, finalErr
			}
		}
		return value, pending
	case *ast.MatchStmt:
		value, err := interpreter.evaluate(statementNode.Value, env)
		if err != nil {
			return nil, err
		}
		for _, candidate := range statementNode.Cases {
			if pattern, ok := candidate.Pattern.(*ast.Name); ok && pattern.Value == "_" {
				return interpreter.scoped(candidate.Body, env)
			}
			patternValue, err := interpreter.evaluate(candidate.Pattern, env)
			if err != nil {
				return nil, err
			}
			if equal(value, patternValue) {
				return interpreter.scoped(candidate.Body, env)
			}
		}
		return nil, nil
	default:
		return nil, runtimeErr(stmt.At(), "internal error: unhandled statement")
	}
}

func (interpreter *Interpreter) makeFunction(functionExpression *ast.FunctionExpr, env *Environment) *Function {
	name := functionExpression.Name
	if name == "" {
		name = "<anonymous>"
	}
	return &Function{Name: name, Params: functionExpression.Params, Body: functionExpression.Body, Expression: functionExpression.Expression, Closure: env, Async: functionExpression.Async}
}

func (interpreter *Interpreter) evaluate(expr ast.Expr, env *Environment) (Value, error) {
	switch expressionNode := expr.(type) {
	case *ast.Literal:
		if text, ok := expressionNode.Value.(string); ok && strings.Contains(text, "#{") {
			return interpreter.interpolate(text, env, expressionNode.Token)
		}
		return expressionNode.Value, nil
	case *ast.Name:
		if expressionNode.Value == "super" {
			me, hasMe := env.Get("me")
			classValue, hasClass := env.Get("__class__")
			methodValue, hasMethod := env.Get("__method__")
			if !hasMe || !hasClass || !hasMethod {
				return nil, runtimeErr(expressionNode.Token, "super can only be used inside an instance method")
			}
			class := classValue.(*GoonlangClass)
			if class.Parent == nil {
				return nil, runtimeErr(expressionNode.Token, "type has no parent implementation")
			}
			methodName := methodValue.(string)
			method, owner, ok := class.Parent.findMethodOwner(methodName)
			if !ok {
				return nil, runtimeErr(expressionNode.Token, "parent type has no method "+methodName)
			}
			return &BoundMethod{Function: method, Receiver: me, Owner: owner}, nil
		}
		value, ok := env.Get(expressionNode.Value)
		if !ok {
			return nil, runtimeErr(expressionNode.Token, "unknown name "+expressionNode.Value)
		}
		return value, nil
	case *ast.Unary:
		right, err := interpreter.evaluate(expressionNode.Right, env)
		if err != nil {
			return nil, err
		}
		switch expressionNode.Op {
		case "!", "not":
			value, err := truth(right, expressionNode.Token)
			return !value, err
		case "await":
			return right, nil // Async functions currently run on the synchronous interpreter.
		case "+":
			if _, ok := number(right); ok {
				return right, nil
			}
			return nil, runtimeErr(expressionNode.Token, "unary + requires a number")
		case "-":
			if integerValue, ok := integer(right); ok {
				return new(big.Int).Neg(integerValue), nil
			}
			if value, ok := right.(float64); ok {
				return -value, nil
			}
			return nil, runtimeErr(expressionNode.Token, "unary - requires a number")
		}
	case *ast.Binary:
		left, err := interpreter.evaluate(expressionNode.Left, env)
		if err != nil {
			return nil, err
		}
		if expressionNode.Op == "and" || expressionNode.Op == "&&" {
			truthy, err := truth(left, expressionNode.Token)
			if err != nil || !truthy {
				return truthy, err
			}
		}
		if expressionNode.Op == "or" || expressionNode.Op == "||" {
			truthy, err := truth(left, expressionNode.Token)
			if err != nil || truthy {
				return truthy, err
			}
		}
		right, err := interpreter.evaluate(expressionNode.Right, env)
		if err != nil {
			return nil, err
		}
		return applyBinary(expressionNode.Token, left, expressionNode.Op, right)
	case *ast.List:
		items := make([]Value, len(expressionNode.Items))
		for index, item := range expressionNode.Items {
			value, err := interpreter.evaluate(item, env)
			if err != nil {
				return nil, err
			}
			items[index] = value
		}
		return &Array{Items: items}, nil
	case *ast.Map:
		result := map[string]Value{}
		for _, item := range expressionNode.Items {
			key, err := interpreter.evaluate(item.Key, env)
			if err != nil {
				return nil, err
			}
			value, err := interpreter.evaluate(item.Value, env)
			if err != nil {
				return nil, err
			}
			result[display(key)] = value
		}
		return result, nil
	case *ast.Property:
		object, err := interpreter.evaluate(expressionNode.Object, env)
		if err != nil {
			return nil, err
		}
		return getProperty(interpreter, object, expressionNode.Name, expressionNode.Token)
	case *ast.Index:
		object, err := interpreter.evaluate(expressionNode.Object, env)
		if err != nil {
			return nil, err
		}
		key, err := interpreter.evaluate(expressionNode.Key, env)
		if err != nil {
			return nil, err
		}
		return getIndex(object, key, expressionNode.Token)
	case *ast.Call:
		callee, err := interpreter.evaluate(expressionNode.Callee, env)
		if err != nil {
			return nil, err
		}
		args := []Value{}
		named := map[string]Value{}
		for _, arg := range expressionNode.Args {
			value, err := interpreter.evaluate(arg.Value, env)
			if err != nil {
				return nil, err
			}
			if arg.Name == "" {
				args = append(args, value)
			} else {
				named[arg.Name] = value
			}
		}
		return interpreter.call(callee, args, named, expressionNode.Token)
	case *ast.FunctionExpr:
		return interpreter.makeFunction(expressionNode, env), nil
	}
	return nil, runtimeErr(expr.At(), "internal error: unhandled expression")
}

func (interpreter *Interpreter) call(callee Value, args []Value, named map[string]Value, at token.Token) (Value, error) {
	switch fn := callee.(type) {
	case *Function:
		return interpreter.callFunction(fn, args, named, nil, nil, at)
	case *BoundMethod:
		return interpreter.callFunction(fn.Function, args, named, fn.Receiver, fn.Owner, at)
	case *NativeFunction:
		return fn.Call(interpreter, args, named, at)
	case *GoonlangClass:
		instance := &GoonlangInstance{Class: fn, Fields: map[string]Value{}}
		for key, value := range fn.Fields {
			instance.Fields[key] = cloneDefault(value)
		}
		if initializer, owner, ok := fn.findMethodOwner("initialize"); ok {
			if _, err := interpreter.callFunction(initializer, args, named, instance, owner, at); err != nil {
				return nil, err
			}
		} else if len(args) != 0 || len(named) != 0 {
			return nil, runtimeErr(at, fn.Name+" takes no constructor arguments")
		}
		return instance, nil
	default:
		return nil, runtimeErr(at, "value of type "+typeName(callee)+" is not callable")
	}
}

// cloneDefault prevents one instance from mutating a top-level collection
// default that every later instance would otherwise share.
func cloneDefault(value Value) Value {
	switch typedValue := value.(type) {
	case *Array:
		items := append([]Value(nil), typedValue.Items...)
		return &Array{Items: items}
	case map[string]Value:
		copy := make(map[string]Value, len(typedValue))
		for key, item := range typedValue {
			copy[key] = item
		}
		return copy
	default:
		return value
	}
}

func (interpreter *Interpreter) callFunction(fn *Function, args []Value, named map[string]Value, receiver Value, owner *GoonlangClass, at token.Token) (Value, error) {
	// Loop and yield state belongs to the current function call. Resetting loop
	// depth prevents stop/next from escaping into a caller; the yield collector
	// makes generator calls deterministic in this synchronous interpreter.
	oldLoopDepth := interpreter.loopDepth
	interpreter.loopDepth = 0 // A stop/next in a called function cannot escape into its caller's loop.
	defer func() { interpreter.loopDepth = oldLoopDepth }()
	interpreter.functionDepth++
	defer func() { interpreter.functionDepth-- }()
	collector := []Value(nil)
	if containsYield(fn.Body) {
		collector = []Value{}
	}
	interpreter.yieldStack = append(interpreter.yieldStack, collector)
	defer func() { interpreter.yieldStack = interpreter.yieldStack[:len(interpreter.yieldStack)-1] }()
	env := NewEnvironment(fn.Closure, fn.Closure.ModulePath)
	if receiver != nil {
		env.Define("me", receiver, false)
		env.Define("__method__", fn.Name, false)
		if owner != nil {
			env.Define("__class__", owner, false)
		}
	}
	if len(args) > len(fn.Params) {
		return nil, runtimeErr(at, fmt.Sprintf("%s expects at most %d arguments, got %d", fn.Name, len(fn.Params), len(args)))
	}
	used := map[string]bool{}
	for index, param := range fn.Params {
		var value Value
		if index < len(args) {
			if _, duplicate := named[param.Name]; duplicate {
				return nil, runtimeErr(at, "argument "+param.Name+" was provided twice")
			}
			value = args[index]
			used[param.Name] = true
		} else if namedValue, ok := named[param.Name]; ok {
			value = namedValue
			used[param.Name] = true
		} else if param.Default != nil {
			var err error
			value, err = interpreter.evaluate(param.Default, env)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, runtimeErr(at, "missing required argument "+param.Name)
		}
		env.Define(param.Name, value, false)
	}
	for name := range named {
		if !used[name] {
			return nil, runtimeErr(at, "unknown argument "+name)
		}
	}
	if fn.Expression != nil {
		value, err := interpreter.evaluate(fn.Expression, env)
		if collector != nil {
			return &Array{Items: collector}, err
		}
		return value, err
	}
	value, err := interpreter.execute(fn.Body, env)
	if ret, ok := err.(ReturnSignal); ok {
		if collector != nil {
			return &Array{Items: collector}, nil
		}
		return ret.Value, nil
	}
	if collector != nil {
		return &Array{Items: collector}, err
	}
	return value, err
}

func containsYield(statements []ast.Stmt) bool {
	for _, stmt := range statements {
		switch statementNode := stmt.(type) {
		case *ast.YieldStmt:
			return true
		case *ast.IfStmt:
			for _, branch := range statementNode.Branches {
				if containsYield(branch.Body) {
					return true
				}
			}
			if containsYield(statementNode.Else) {
				return true
			}
		case *ast.ForStmt:
			if containsYield(statementNode.Body) {
				return true
			}
		case *ast.WhileStmt:
			if containsYield(statementNode.Body) {
				return true
			}
		case *ast.TryStmt:
			if containsYield(statementNode.Body) || containsYield(statementNode.Catch) || containsYield(statementNode.Finally) {
				return true
			}
		case *ast.MatchStmt:
			for _, arm := range statementNode.Cases {
				if containsYield(arm.Body) {
					return true
				}
			}
		case *ast.WithStmt:
			if containsYield(statementNode.Body) {
				return true
			}
		}
	}
	return false
}

func (interpreter *Interpreter) assign(target ast.Expr, value Value, env *Environment, at token.Token) error {
	switch targetNode := target.(type) {
	case *ast.Name:
		if err := env.Assign(targetNode.Value, value); err != nil {
			return runtimeErr(at, err.Error())
		}
		return nil
	case *ast.Property:
		object, err := interpreter.evaluate(targetNode.Object, env)
		if err != nil {
			return err
		}
		return setProperty(object, targetNode.Name, value, at)
	case *ast.Index:
		object, err := interpreter.evaluate(targetNode.Object, env)
		if err != nil {
			return err
		}
		key, err := interpreter.evaluate(targetNode.Key, env)
		if err != nil {
			return err
		}
		switch collection := object.(type) {
		case map[string]Value:
			collection[display(key)] = value
			return nil
		case *Array:
			idx, ok := integer(key)
			if !ok || !idx.IsInt64() {
				return runtimeErr(at, "array index must be an integer")
			}
			index := idx.Int64()
			if index < -int64(len(collection.Items)) || index >= int64(len(collection.Items)) {
				return runtimeErr(at, "array index out of range")
			}
			integerIndex := int(index)
			if integerIndex < 0 {
				integerIndex += len(collection.Items)
			}
			if integerIndex < 0 || integerIndex >= len(collection.Items) {
				return runtimeErr(at, "array index out of range")
			}
			collection.Items[integerIndex] = value
			return nil
		default:
			return runtimeErr(at, "indexed value cannot be assigned")
		}
	default:
		return runtimeErr(at, "invalid assignment target")
	}
}
