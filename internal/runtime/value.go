// Package runtime evaluates Goonlang ASTs and provides the dynamic value model.
// Native integrations use the same callable/object interfaces as user code so
// libraries such as net.http do not need special syntax in the parser.
package runtime

import (
	"fmt"
	"math"
	"math/big"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"goonlang/internal/syntax/ast"
	"goonlang/internal/syntax/token"
)

type Value any

type Range struct {
	Start, End int64
	Inclusive  bool
}
type Array struct{ Items []Value }

// Function stores parsed code together with the lexical environment it was
// created in; calls make a child environment instead of copying captured data.
type Function struct {
	Name       string
	Params     []ast.Parameter
	Body       []ast.Stmt
	Expression ast.Expr
	Closure    *Environment
	Async      bool
}

type NativeFunction struct {
	Name string
	Call func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error)
}

type BoundMethod struct {
	Function *Function
	Receiver Value
	Owner    *GoonlangClass
}

type GoonlangClass struct {
	Name    string
	Parent  *GoonlangClass
	Fields  map[string]Value
	Methods map[string]*Function
}

type GoonlangInstance struct {
	Class  *GoonlangClass
	Fields map[string]Value
}

type NativeObject struct {
	Kind    string
	Fields  map[string]Value
	Methods map[string]func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error)
}

type Module struct{ Values map[string]Value }

type RuntimeError struct {
	Token   token.Token
	Message string
}

func (e *RuntimeError) Error() string { return e.Message }

type ReturnSignal struct{ Value Value }
type BreakSignal struct{}
type ContinueSignal struct{}

func (ReturnSignal) Error() string   { return "return" }
func (BreakSignal) Error() string    { return "break" }
func (ContinueSignal) Error() string { return "continue" }

func display(v Value) string {
	return displayDepth(v, 0)
}

// displayDepth bounds recursive formatting so a self-referential array or hash
// remains inspectable instead of recursing until the Go stack is exhausted.
func displayDepth(v Value, depth int) string {
	if depth > 64 {
		return "<nested>"
	}
	switch x := v.(type) {
	case nil:
		return "nil"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return x
	case *big.Int:
		return x.String()
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if math.IsNaN(x) {
			return "nan"
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case *Array:
		parts := make([]string, len(x.Items))
		for i, item := range x.Items {
			parts[i] = displayDepth(item, depth+1)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]Value:
		parts := make([]string, 0, len(x))
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+": "+displayDepth(x[k], depth+1))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case Range:
		end := ".."
		if !x.Inclusive {
			end = "..."
		}
		return fmt.Sprintf("%d%s%d", x.Start, end, x.End)
	case *Function:
		return "<fn " + x.Name + ">"
	case *NativeFunction:
		return "<native fn " + x.Name + ">"
	case *GoonlangClass:
		return "<type " + x.Name + ">"
	case *GoonlangInstance:
		return "<" + x.Class.Name + " instance>"
	case *Module:
		return "<module>"
	case *NativeObject:
		return "<" + x.Kind + ">"
	default:
		return fmt.Sprint(v)
	}
}

func typeName(v Value) string {
	switch v.(type) {
	case nil:
		return "Nil"
	case bool:
		return "Bool"
	case *big.Int, int64:
		return "Int"
	case float64:
		return "Float"
	case string:
		return "String"
	case *Array:
		return "Array"
	case map[string]Value:
		return "Hash"
	case Range:
		return "Range"
	case *Function, *NativeFunction, *BoundMethod:
		return "Function"
	case *GoonlangClass:
		return "Type"
	case *GoonlangInstance:
		return "Instance"
	case *Module:
		return "Module"
	case *NativeObject:
		return "Object"
	default:
		return "Unknown"
	}
}

func number(v Value) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case *big.Int:
		f, _ := new(big.Float).SetInt(n).Float64()
		return f, true
	case float64:
		return n, true
	}
	return 0, false
}

func integer(v Value) (*big.Int, bool) {
	switch n := v.(type) {
	case *big.Int:
		return new(big.Int).Set(n), true
	case int64:
		return big.NewInt(n), true
	case float64:
		if math.Trunc(n) == n {
			if n >= float64(math.MinInt64) && n < float64(math.MaxInt64) {
				return big.NewInt(int64(n)), true
			}
		}
	}
	return nil, false
}

func equal(a, b Value) bool {
	if ai, ok := integer(a); ok {
		if bi, ok := integer(b); ok {
			return ai.Cmp(bi) == 0
		}
	}
	if af, ok := number(a); ok {
		if bf, ok := number(b); ok {
			return af == bf
		}
	}
	switch x := a.(type) {
	case *Function:
		y, ok := b.(*Function)
		return ok && x == y
	case *NativeFunction:
		y, ok := b.(*NativeFunction)
		return ok && x == y
	case *GoonlangClass:
		y, ok := b.(*GoonlangClass)
		return ok && x == y
	case *GoonlangInstance:
		y, ok := b.(*GoonlangInstance)
		return ok && x == y
	case *NativeObject:
		y, ok := b.(*NativeObject)
		return ok && x == y
	case *Module:
		y, ok := b.(*Module)
		return ok && x == y
	case *BoundMethod:
		y, ok := b.(*BoundMethod)
		return ok && x == y
	}
	return reflect.DeepEqual(a, b)
}

func runtimeErr(t token.Token, message string) error {
	return &RuntimeError{Token: t, Message: message}
}
