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

func (runtimeError *RuntimeError) Error() string { return runtimeError.Message }

type ReturnSignal struct{ Value Value }
type BreakSignal struct{}
type ContinueSignal struct{}

func (ReturnSignal) Error() string   { return "return" }
func (BreakSignal) Error() string    { return "break" }
func (ContinueSignal) Error() string { return "continue" }

func display(value Value) string {
	return displayDepth(value, 0)
}

// displayDepth bounds recursive formatting so a self-referential array or hash
// remains inspectable instead of recursing until the Go stack is exhausted.
func displayDepth(value Value, depth int) string {
	if depth > 64 {
		return "<nested>"
	}
	switch typedValue := value.(type) {
	case nil:
		return "nil"
	case bool:
		if typedValue {
			return "true"
		}
		return "false"
	case string:
		return typedValue
	case *big.Int:
		return typedValue.String()
	case int64:
		return strconv.FormatInt(typedValue, 10)
	case float64:
		if math.IsNaN(typedValue) {
			return "nan"
		}
		return strconv.FormatFloat(typedValue, 'g', -1, 64)
	case *Array:
		parts := make([]string, len(typedValue.Items))
		for index, item := range typedValue.Items {
			parts[index] = displayDepth(item, depth+1)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]Value:
		parts := make([]string, 0, len(typedValue))
		keys := make([]string, 0, len(typedValue))
		for key := range typedValue {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			parts = append(parts, key+": "+displayDepth(typedValue[key], depth+1))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case Range:
		end := ".."
		if !typedValue.Inclusive {
			end = "..."
		}
		return fmt.Sprintf("%d%s%d", typedValue.Start, end, typedValue.End)
	case *Function:
		return "<fn " + typedValue.Name + ">"
	case *NativeFunction:
		return "<native fn " + typedValue.Name + ">"
	case *GoonlangClass:
		return "<type " + typedValue.Name + ">"
	case *GoonlangInstance:
		return "<" + typedValue.Class.Name + " instance>"
	case *Module:
		return "<module>"
	case *NativeObject:
		return "<" + typedValue.Kind + ">"
	default:
		return fmt.Sprint(value)
	}
}

func typeName(value Value) string {
	switch value.(type) {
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

func number(value Value) (float64, bool) {
	switch typedValue := value.(type) {
	case int64:
		return float64(typedValue), true
	case *big.Int:
		floatValue, _ := new(big.Float).SetInt(typedValue).Float64()
		return floatValue, true
	case float64:
		return typedValue, true
	}
	return 0, false
}

func integer(value Value) (*big.Int, bool) {
	switch typedValue := value.(type) {
	case *big.Int:
		return new(big.Int).Set(typedValue), true
	case int64:
		return big.NewInt(typedValue), true
	case float64:
		if math.Trunc(typedValue) == typedValue {
			if typedValue >= float64(math.MinInt64) && typedValue < float64(math.MaxInt64) {
				return big.NewInt(int64(typedValue)), true
			}
		}
	}
	return nil, false
}

func equal(leftValue, rightValue Value) bool {
	if ai, ok := integer(leftValue); ok {
		if bi, ok := integer(rightValue); ok {
			return ai.Cmp(bi) == 0
		}
	}
	if af, ok := number(leftValue); ok {
		if bf, ok := number(rightValue); ok {
			return af == bf
		}
	}
	switch leftVariant := leftValue.(type) {
	case *Function:
		rightFunction, ok := rightValue.(*Function)
		return ok && leftVariant == rightFunction
	case *NativeFunction:
		rightNativeFunction, ok := rightValue.(*NativeFunction)
		return ok && leftVariant == rightNativeFunction
	case *GoonlangClass:
		rightGoonlangClass, ok := rightValue.(*GoonlangClass)
		return ok && leftVariant == rightGoonlangClass
	case *GoonlangInstance:
		rightGoonlangInstance, ok := rightValue.(*GoonlangInstance)
		return ok && leftVariant == rightGoonlangInstance
	case *NativeObject:
		rightNativeObject, ok := rightValue.(*NativeObject)
		return ok && leftVariant == rightNativeObject
	case *Module:
		rightModule, ok := rightValue.(*Module)
		return ok && leftVariant == rightModule
	case *BoundMethod:
		rightBoundMethod, ok := rightValue.(*BoundMethod)
		return ok && leftVariant == rightBoundMethod
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func runtimeErr(sourceToken token.Token, message string) error {
	return &RuntimeError{Token: sourceToken, Message: message}
}
