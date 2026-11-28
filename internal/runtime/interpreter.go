package runtime

import (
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
	Out           io.Writer
	Err           io.Writer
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
	i := &Interpreter{Out: out, Err: errOut, RootDir: root, modules: map[string]*moduleRecord{}, stdModules: map[string]*Module{}}
	i.Globals = NewEnvironment(nil, "")
	i.installBuiltins()
	i.installStandardModules()
	return i
}

func (i *Interpreter) RunFile(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	source, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", path, err)
	}
	if i.RootDir == "." {
		i.RootDir = filepath.Dir(abs)
	}
	env := NewEnvironment(i.Globals, abs)
	_, err = i.RunSource(abs, string(source), env)
	return err
}

func (i *Interpreter) RunSource(name, source string, env *Environment) (Value, error) {
	tokens, err := lexer.Lex(name, source)
	if err != nil {
		return nil, err
	}
	program, err := parser.Parse(name, tokens)
	if err != nil {
		return nil, err
	}
	return i.execute(program.Statements, env)
}

func (i *Interpreter) execute(statements []ast.Stmt, env *Environment) (Value, error) {
	var result Value
	for _, stmt := range statements {
		value, err := i.executeStatement(stmt, env)
		if err != nil {
			return nil, err
		}
		result = value
	}
	return result, nil
}

func (i *Interpreter) scoped(statements []ast.Stmt, parent *Environment) (Value, error) {
	return i.execute(statements, NewEnvironment(parent, parent.ModulePath))
}

// executeStatement is the AST-to-runtime boundary. Keeping statement behavior
// in one visitor makes control-flow signals and source-aware errors consistent
// across top-level code, functions, modules, and nested blocks.
func (i *Interpreter) executeStatement(stmt ast.Stmt, env *Environment) (Value, error) {
	switch n := stmt.(type) {
	case *ast.ExprStmt:
		return i.evaluate(n.Expression, env)
	case *ast.VarDecl:
		var value Value
		if n.Value != nil {
			var err error
			value, err = i.evaluate(n.Value, env)
			if err != nil {
				return nil, err
			}
		}
		if n.Constant {
			if _, exists := env.Values[n.Name]; exists {
				return nil, runtimeErr(n.Token, "constant "+n.Name+" is already defined in this scope")
			}
		}
		env.Define(n.Name, value, n.Constant)
		return value, nil
	case *ast.Assign:
		value, err := i.evaluate(n.Value, env)
		if err != nil {
			return nil, err
		}
		if n.Op != "=" {
			old, e := i.evaluate(n.Target, env)
			if e != nil {
				return nil, e
			}
			value, err = applyBinary(n.Token, old, n.Op[:1], value)
			if err != nil {
				return nil, err
			}
		}
		if err = i.assign(n.Target, value, env, n.Token); err != nil {
			return nil, err
		}
		return value, nil
	case *ast.FnDecl:
		fn := i.makeFunction(n.Function, env)
		env.Define(n.Function.Name, fn, false)
		return fn, nil
	case *ast.TypeDecl:
		class := &GoonlangClass{Name: n.Name, Fields: map[string]Value{}, Methods: map[string]*Function{}}
		if n.Parent != "" {
			parentValue, ok := env.Get(n.Parent)
			if !ok {
				return nil, runtimeErr(n.Token, "unknown parent type "+n.Parent)
			}
			parent, ok := parentValue.(*GoonlangClass)
			if !ok {
				return nil, runtimeErr(n.Token, n.Parent+" is not a type")
			}
			class.Parent = parent
		}
		if class.Parent != nil {
			for k, v := range class.Parent.Fields {
				class.Fields[k] = cloneDefault(v)
			}
		}
		for _, member := range n.Body {
			switch m := member.(type) {
			case *ast.Assign:
				name, ok := m.Target.(*ast.Name)
				if !ok || m.Op != "=" {
					return nil, runtimeErr(m.Token, "type fields must use name = value")
				}
				value, err := i.evaluate(m.Value, env)
				if err != nil {
					return nil, err
				}
				class.Fields[name.Value] = value
			case *ast.FnDecl:
				class.Methods[m.Function.Name] = i.makeFunction(m.Function, env)
			case *ast.VarDecl:
				var value Value
				if m.Value != nil {
					var err error
					value, err = i.evaluate(m.Value, env)
					if err != nil {
						return nil, err
					}
				}
				class.Fields[m.Name] = value
			default:
				return nil, runtimeErr(member.At(), "only fields and functions are allowed directly inside a type")
			}
		}
		env.Define(n.Name, class, false)
		return class, nil
	case *ast.IfStmt:
		for _, branch := range n.Branches {
			condition, err := i.evaluate(branch.Condition, env)
			if err != nil {
				return nil, err
			}
			ok, err := truth(condition, branch.Condition.At())
			if err != nil {
				return nil, err
			}
			if ok {
				return i.scoped(branch.Body, env)
			}
		}
		if n.Else != nil {
			return i.scoped(n.Else, env)
		}
		return nil, nil
	case *ast.ForStmt:
		iterable, err := i.evaluate(n.Iterable, env)
		if err != nil {
			return nil, err
		}
		items, err := iterableValues(iterable, n.Token)
		if err != nil {
			return nil, err
		}
		var last Value
		for _, item := range items {
			loopEnv := NewEnvironment(env, env.ModulePath)
			loopEnv.Define(n.Name, item, false)
			i.loopDepth++
			last, err = i.execute(n.Body, loopEnv)
			i.loopDepth--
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
			condition, err := i.evaluate(n.Condition, env)
			if err != nil {
				return nil, err
			}
			ok, err := truth(condition, n.Condition.At())
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			i.loopDepth++
			last, err = i.execute(n.Body, NewEnvironment(env, env.ModulePath))
			i.loopDepth--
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
		if i.functionDepth == 0 {
			return nil, runtimeErr(n.Token, "ret can only be used inside a function")
		}
		var value Value
		var err error
		if n.Value != nil {
			value, err = i.evaluate(n.Value, env)
		}
		if err != nil {
			return nil, err
		}
		return nil, ReturnSignal{Value: value}
	case *ast.BreakStmt:
		if i.loopDepth == 0 {
			return nil, runtimeErr(n.Token, "stop can only be used inside a loop")
		}
		return nil, BreakSignal{}
	case *ast.ContinueStmt:
		if i.loopDepth == 0 {
			return nil, runtimeErr(n.Token, "next can only be used inside a loop")
		}
		return nil, ContinueSignal{}
	case *ast.YieldStmt:
		if len(i.yieldStack) == 0 || i.yieldStack[len(i.yieldStack)-1] == nil {
			return nil, runtimeErr(n.Token, "yield can only be used inside a generator function")
		}
		var value Value
		if n.Value != nil {
			var err error
			value, err = i.evaluate(n.Value, env)
			if err != nil {
				return nil, err
			}
		}
		last := len(i.yieldStack) - 1
		i.yieldStack[last] = append(i.yieldStack[last], value)
		return nil, nil
	case *ast.WithStmt:
		resource, err := i.evaluate(n.Resource, env)
		if err != nil {
			return nil, err
		}
		enter, err := getProperty(i, resource, "enter", n.Token)
		if err != nil {
			return nil, runtimeErr(n.Token, "with value must provide enter() and exit(error) methods")
		}
		entered, err := i.call(enter, nil, nil, n.Token)
		if err != nil {
			return nil, err
		}
		if entered == nil {
			entered = resource
		}
		withEnv := NewEnvironment(env, env.ModulePath)
		if n.Name != "" {
			withEnv.Define(n.Name, entered, false)
		}
		value, pending := i.execute(n.Body, withEnv)
		exit, exitErr := getProperty(i, resource, "exit", n.Token)
		if exitErr != nil {
			return nil, runtimeErr(n.Token, "with value must provide enter() and exit(error) methods")
		}
		var errorValue Value
		if pending != nil {
			errorValue = pending.Error()
		}
		suppress, exitErr := i.call(exit, []Value{errorValue}, nil, n.Token)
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
		module, err := i.importModule(n.Module, env, n.Token)
		if err != nil {
			return nil, err
		}
		if len(n.Names) == 0 {
			env.Define(n.Alias, module, false)
			return module, nil
		}
		for _, imported := range n.Names {
			if strings.HasPrefix(imported.Name, "_") {
				return nil, runtimeErr(n.Token, "module names beginning with _ are private")
			}
			value, ok := module.Values[imported.Name]
			if !ok {
				return nil, runtimeErr(n.Token, fmt.Sprintf("module %s has no exported name %s", n.Module, imported.Name))
			}
			env.Define(imported.Alias, value, false)
		}
		return nil, nil
	case *ast.RaiseStmt:
		value, err := i.evaluate(n.Value, env)
		if err != nil {
			return nil, err
		}
		return nil, runtimeErr(n.Token, display(value))
	case *ast.TryStmt:
		value, pending := i.execute(n.Body, NewEnvironment(env, env.ModulePath))
		if pending != nil && n.Catch != nil {
			if _, signal := pending.(ReturnSignal); !signal {
				if _, signal = pending.(BreakSignal); !signal {
					if _, signal = pending.(ContinueSignal); !signal {
						catchEnv := NewEnvironment(env, env.ModulePath)
						if n.CatchName != "" {
							catchEnv.Define(n.CatchName, map[string]Value{"message": pending.Error(), "type": "Error"}, false)
						}
						value, pending = i.execute(n.Catch, catchEnv)
					}
				}
			}
		}
		if n.Finally != nil {
			_, finalErr := i.execute(n.Finally, NewEnvironment(env, env.ModulePath))
			if finalErr != nil {
				return nil, finalErr
			}
		}
		return value, pending
	case *ast.MatchStmt:
		value, err := i.evaluate(n.Value, env)
		if err != nil {
			return nil, err
		}
		for _, candidate := range n.Cases {
			if pattern, ok := candidate.Pattern.(*ast.Name); ok && pattern.Value == "_" {
				return i.scoped(candidate.Body, env)
			}
			patternValue, err := i.evaluate(candidate.Pattern, env)
			if err != nil {
				return nil, err
			}
			if equal(value, patternValue) {
				return i.scoped(candidate.Body, env)
			}
		}
		return nil, nil
	default:
		return nil, runtimeErr(stmt.At(), "internal error: unhandled statement")
	}
}

func (i *Interpreter) makeFunction(n *ast.FunctionExpr, env *Environment) *Function {
	name := n.Name
	if name == "" {
		name = "<anonymous>"
	}
	return &Function{Name: name, Params: n.Params, Body: n.Body, Expression: n.Expression, Closure: env, Async: n.Async}
}

func (i *Interpreter) evaluate(expr ast.Expr, env *Environment) (Value, error) {
	switch n := expr.(type) {
	case *ast.Literal:
		if text, ok := n.Value.(string); ok && strings.Contains(text, "#{") {
			return i.interpolate(text, env, n.Token)
		}
		return n.Value, nil
	case *ast.Name:
		if n.Value == "super" {
			me, hasMe := env.Get("me")
			classValue, hasClass := env.Get("__class__")
			methodValue, hasMethod := env.Get("__method__")
			if !hasMe || !hasClass || !hasMethod {
				return nil, runtimeErr(n.Token, "super can only be used inside an instance method")
			}
			class := classValue.(*GoonlangClass)
			if class.Parent == nil {
				return nil, runtimeErr(n.Token, "type has no parent implementation")
			}
			methodName := methodValue.(string)
			method, owner, ok := class.Parent.findMethodOwner(methodName)
			if !ok {
				return nil, runtimeErr(n.Token, "parent type has no method "+methodName)
			}
			return &BoundMethod{Function: method, Receiver: me, Owner: owner}, nil
		}
		value, ok := env.Get(n.Value)
		if !ok {
			return nil, runtimeErr(n.Token, "unknown name "+n.Value)
		}
		return value, nil
	case *ast.Unary:
		right, err := i.evaluate(n.Right, env)
		if err != nil {
			return nil, err
		}
		switch n.Op {
		case "!", "not":
			value, err := truth(right, n.Token)
			return !value, err
		case "await":
			return right, nil // Async functions currently run on the synchronous interpreter.
		case "+":
			if _, ok := number(right); ok {
				return right, nil
			}
			return nil, runtimeErr(n.Token, "unary + requires a number")
		case "-":
			if v, ok := integer(right); ok {
				return new(big.Int).Neg(v), nil
			}
			if v, ok := right.(float64); ok {
				return -v, nil
			}
			return nil, runtimeErr(n.Token, "unary - requires a number")
		}
	case *ast.Binary:
		left, err := i.evaluate(n.Left, env)
		if err != nil {
			return nil, err
		}
		if n.Op == "and" || n.Op == "&&" {
			truthy, e := truth(left, n.Token)
			if e != nil || !truthy {
				return truthy, e
			}
		}
		if n.Op == "or" || n.Op == "||" {
			truthy, e := truth(left, n.Token)
			if e != nil || truthy {
				return truthy, e
			}
		}
		right, err := i.evaluate(n.Right, env)
		if err != nil {
			return nil, err
		}
		return applyBinary(n.Token, left, n.Op, right)
	case *ast.List:
		items := make([]Value, len(n.Items))
		for k, item := range n.Items {
			value, err := i.evaluate(item, env)
			if err != nil {
				return nil, err
			}
			items[k] = value
		}
		return &Array{Items: items}, nil
	case *ast.Map:
		result := map[string]Value{}
		for _, item := range n.Items {
			key, err := i.evaluate(item.Key, env)
			if err != nil {
				return nil, err
			}
			value, err := i.evaluate(item.Value, env)
			if err != nil {
				return nil, err
			}
			result[display(key)] = value
		}
		return result, nil
	case *ast.Property:
		object, err := i.evaluate(n.Object, env)
		if err != nil {
			return nil, err
		}
		return getProperty(i, object, n.Name, n.Token)
	case *ast.Index:
		object, err := i.evaluate(n.Object, env)
		if err != nil {
			return nil, err
		}
		key, err := i.evaluate(n.Key, env)
		if err != nil {
			return nil, err
		}
		return getIndex(object, key, n.Token)
	case *ast.Call:
		callee, err := i.evaluate(n.Callee, env)
		if err != nil {
			return nil, err
		}
		args := []Value{}
		named := map[string]Value{}
		for _, arg := range n.Args {
			value, e := i.evaluate(arg.Value, env)
			if e != nil {
				return nil, e
			}
			if arg.Name == "" {
				args = append(args, value)
			} else {
				named[arg.Name] = value
			}
		}
		return i.call(callee, args, named, n.Token)
	case *ast.FunctionExpr:
		return i.makeFunction(n, env), nil
	}
	return nil, runtimeErr(expr.At(), "internal error: unhandled expression")
}

func (i *Interpreter) call(callee Value, args []Value, named map[string]Value, at token.Token) (Value, error) {
	switch fn := callee.(type) {
	case *Function:
		return i.callFunction(fn, args, named, nil, nil, at)
	case *BoundMethod:
		return i.callFunction(fn.Function, args, named, fn.Receiver, fn.Owner, at)
	case *NativeFunction:
		return fn.Call(i, args, named, at)
	case *GoonlangClass:
		instance := &GoonlangInstance{Class: fn, Fields: map[string]Value{}}
		for key, value := range fn.Fields {
			instance.Fields[key] = cloneDefault(value)
		}
		if initializer, owner, ok := fn.findMethodOwner("initialize"); ok {
			if _, err := i.callFunction(initializer, args, named, instance, owner, at); err != nil {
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
	switch v := value.(type) {
	case *Array:
		items := append([]Value(nil), v.Items...)
		return &Array{Items: items}
	case map[string]Value:
		copy := make(map[string]Value, len(v))
		for key, item := range v {
			copy[key] = item
		}
		return copy
	default:
		return value
	}
}

func (i *Interpreter) callFunction(fn *Function, args []Value, named map[string]Value, receiver Value, owner *GoonlangClass, at token.Token) (Value, error) {
	// Loop and yield state belongs to the current function call. Resetting loop
	// depth prevents stop/next from escaping into a caller; the yield collector
	// makes generator calls deterministic in this synchronous interpreter.
	oldLoopDepth := i.loopDepth
	i.loopDepth = 0 // A stop/next in a called function cannot escape into its caller's loop.
	defer func() { i.loopDepth = oldLoopDepth }()
	i.functionDepth++
	defer func() { i.functionDepth-- }()
	collector := []Value(nil)
	if containsYield(fn.Body) {
		collector = []Value{}
	}
	i.yieldStack = append(i.yieldStack, collector)
	defer func() { i.yieldStack = i.yieldStack[:len(i.yieldStack)-1] }()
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
			value, err = i.evaluate(param.Default, env)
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
		value, err := i.evaluate(fn.Expression, env)
		if collector != nil {
			return &Array{Items: collector}, err
		}
		return value, err
	}
	value, err := i.execute(fn.Body, env)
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
		switch n := stmt.(type) {
		case *ast.YieldStmt:
			return true
		case *ast.IfStmt:
			for _, branch := range n.Branches {
				if containsYield(branch.Body) {
					return true
				}
			}
			if containsYield(n.Else) {
				return true
			}
		case *ast.ForStmt:
			if containsYield(n.Body) {
				return true
			}
		case *ast.WhileStmt:
			if containsYield(n.Body) {
				return true
			}
		case *ast.TryStmt:
			if containsYield(n.Body) || containsYield(n.Catch) || containsYield(n.Finally) {
				return true
			}
		case *ast.MatchStmt:
			for _, arm := range n.Cases {
				if containsYield(arm.Body) {
					return true
				}
			}
		case *ast.WithStmt:
			if containsYield(n.Body) {
				return true
			}
		}
	}
	return false
}

func (i *Interpreter) assign(target ast.Expr, value Value, env *Environment, at token.Token) error {
	switch n := target.(type) {
	case *ast.Name:
		if err := env.Assign(n.Value, value); err != nil {
			return runtimeErr(at, err.Error())
		}
		return nil
	case *ast.Property:
		object, err := i.evaluate(n.Object, env)
		if err != nil {
			return err
		}
		return setProperty(object, n.Name, value, at)
	case *ast.Index:
		object, err := i.evaluate(n.Object, env)
		if err != nil {
			return err
		}
		key, err := i.evaluate(n.Key, env)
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
			k := int(index)
			if k < 0 {
				k += len(collection.Items)
			}
			if k < 0 || k >= len(collection.Items) {
				return runtimeErr(at, "array index out of range")
			}
			collection.Items[k] = value
			return nil
		default:
			return runtimeErr(at, "indexed value cannot be assigned")
		}
	default:
		return runtimeErr(at, "invalid assignment target")
	}
}
