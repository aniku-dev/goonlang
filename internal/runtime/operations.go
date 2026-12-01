package runtime

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"

	"goonlang/internal/syntax/ast"
	"goonlang/internal/syntax/lexer"
	"goonlang/internal/syntax/parser"
	"goonlang/internal/syntax/token"
)

// truth centralizes Goonlang's deliberately narrow truthiness rule so if, while,
// logical operators, assertions, and collection filters behave consistently.
func truth(value Value, at token.Token) (bool, error) {
	switch typedValue := value.(type) {
	case nil:
		return false, nil
	case bool:
		return typedValue, nil
	default:
		return false, runtimeErr(at, "conditions must be Bool or nil, got "+typeName(value))
	}
}

// applyBinary is the single semantic path for parsed operators and compound
// assignments. Integer paths preserve arbitrary precision; float coercion is
// used only when at least one operand is floating-point.
func applyBinary(at token.Token, left Value, op string, right Value) (Value, error) {
	switch op {
	case "==":
		return equal(left, right), nil
	case "ne":
		return !equal(left, right), nil
	case "and", "&&":
		rightTruthy, err := truth(right, at)
		return rightTruthy, err
	case "or", "||":
		rightTruthy, err := truth(right, at)
		return rightTruthy, err
	case "in":
		switch container := right.(type) {
		case *Array:
			for _, item := range container.Items {
				if equal(left, item) {
					return true, nil
				}
			}
			return false, nil
		case map[string]Value:
			_, ok := container[display(left)]
			return ok, nil
		case string:
			needle, ok := left.(string)
			if !ok {
				return nil, runtimeErr(at, "string membership requires a String value")
			}
			return strings.Contains(container, needle), nil
		case Range:
			integerValue, ok := integer(left)
			if !ok || !integerValue.IsInt64() {
				return false, nil
			}
			integerResult := integerValue.Int64()
			if container.Start <= container.End {
				if container.Inclusive {
					return integerResult >= container.Start && integerResult <= container.End, nil
				}
				return integerResult >= container.Start && integerResult < container.End, nil
			}
			if container.Inclusive {
				return integerResult <= container.Start && integerResult >= container.End, nil
			}
			return integerResult <= container.Start && integerResult > container.End, nil
		default:
			return nil, runtimeErr(at, "right operand of in must be a collection")
		}
	case "..", "...":
		start, ok1 := integer(left)
		end, ok2 := integer(right)
		if !ok1 || !ok2 || !start.IsInt64() || !end.IsInt64() {
			return nil, runtimeErr(at, "range endpoints must fit in a signed 64-bit integer")
		}
		return Range{Start: start.Int64(), End: end.Int64(), Inclusive: op == ".."}, nil
	case "<", "<=", ">", ">=":
		if leftValue, ok := left.(string); ok {
			rightValue, ok := right.(string)
			if !ok {
				return nil, runtimeErr(at, "cannot compare String with "+typeName(right))
			}
			switch op {
			case "<":
				return leftValue < rightValue, nil
			case "<=":
				return leftValue <= rightValue, nil
			case ">":
				return leftValue > rightValue, nil
			default:
				return leftValue >= rightValue, nil
			}
		}
		if leftValue, ok1 := integer(left); ok1 {
			if rightValue, ok2 := integer(right); ok2 {
				cmp := leftValue.Cmp(rightValue)
				switch op {
				case "<":
					return cmp < 0, nil
				case "<=":
					return cmp <= 0, nil
				case ">":
					return cmp > 0, nil
				default:
					return cmp >= 0, nil
				}
			}
		}
		leftValue, ok1 := number(left)
		rightValue, ok2 := number(right)
		if !ok1 || !ok2 {
			return nil, runtimeErr(at, "comparison requires two numbers or two strings")
		}
		switch op {
		case "<":
			return leftValue < rightValue, nil
		case "<=":
			return leftValue <= rightValue, nil
		case ">":
			return leftValue > rightValue, nil
		default:
			return leftValue >= rightValue, nil
		}
	}

	if op == "+" {
		if leftValue, ok := left.(string); ok {
			rightValue, ok := right.(string)
			if ok {
				return leftValue + rightValue, nil
			}
		}
		if leftValue, ok := left.(*Array); ok {
			rightValue, ok := right.(*Array)
			if ok {
				joined := append(append([]Value{}, leftValue.Items...), rightValue.Items...)
				return &Array{Items: joined}, nil
			}
		}
	}
	if leftValue, ok1 := integer(left); ok1 {
		if rightValue, ok2 := integer(right); ok2 {
			switch op {
			case "+":
				return new(big.Int).Add(leftValue, rightValue), nil
			case "-":
				return new(big.Int).Sub(leftValue, rightValue), nil
			case "*":
				return new(big.Int).Mul(leftValue, rightValue), nil
			case "//":
				if rightValue.Sign() == 0 {
					return nil, runtimeErr(at, "division by zero")
				}
				return new(big.Int).Quo(leftValue, rightValue), nil
			case "%":
				if rightValue.Sign() == 0 {
					return nil, runtimeErr(at, "division by zero")
				}
				return new(big.Int).Rem(leftValue, rightValue), nil
			case "**":
				if !rightValue.IsInt64() || rightValue.Sign() < 0 || rightValue.Int64() > 1_000_000 {
					return nil, runtimeErr(at, "integer exponent must be between 0 and 1000000")
				}
				return new(big.Int).Exp(leftValue, rightValue, nil), nil
			case "&":
				return new(big.Int).And(leftValue, rightValue), nil
			case "|":
				return new(big.Int).Or(leftValue, rightValue), nil
			case "^":
				return new(big.Int).Xor(leftValue, rightValue), nil
			case "<<", ">>":
				if !rightValue.IsUint64() || rightValue.Uint64() > 1_000_000 {
					return nil, runtimeErr(at, "shift count is outside the supported range")
				}
				if op == "<<" {
					return new(big.Int).Lsh(leftValue, uint(rightValue.Uint64())), nil
				}
				return new(big.Int).Rsh(leftValue, uint(rightValue.Uint64())), nil
			}
		}
	}
	leftValue, ok1 := number(left)
	rightValue, ok2 := number(right)
	if !ok1 || !ok2 {
		return nil, runtimeErr(at, "operator "+op+" requires compatible values")
	}
	switch op {
	case "+":
		return leftValue + rightValue, nil
	case "-":
		return leftValue - rightValue, nil
	case "*":
		return leftValue * rightValue, nil
	case "/":
		if rightValue == 0 {
			return nil, runtimeErr(at, "division by zero")
		}
		return leftValue / rightValue, nil
	case "//":
		if rightValue == 0 {
			return nil, runtimeErr(at, "division by zero")
		}
		return math.Floor(leftValue / rightValue), nil
	case "%":
		if rightValue == 0 {
			return nil, runtimeErr(at, "division by zero")
		}
		return math.Mod(leftValue, rightValue), nil
	case "**":
		return math.Pow(leftValue, rightValue), nil
	default:
		return nil, runtimeErr(at, "unsupported operator "+op)
	}
}

// iterableValues snapshots map keys in sorted order and caps materialized
// ranges, keeping iteration deterministic and protecting accidental huge loops.
func iterableValues(value Value, at token.Token) ([]Value, error) {
	switch typedValue := value.(type) {
	case *Array:
		return typedValue.Items, nil
	case string:
		result := []Value{}
		for _, runeValue := range typedValue {
			result = append(result, string(runeValue))
		}
		return result, nil
	case map[string]Value:
		keys := make([]string, 0, len(typedValue))
		for key := range typedValue {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		result := make([]Value, len(keys))
		for keyIndex, key := range keys {
			result[keyIndex] = key
		}
		return result, nil
	case Range:
		distance := new(big.Int).Sub(big.NewInt(typedValue.End), big.NewInt(typedValue.Start))
		distance.Abs(distance)
		if distance.Cmp(big.NewInt(1_000_000)) > 0 {
			return nil, runtimeErr(at, "range exceeds the one-million-item safety limit")
		}
		result := []Value{}
		if typedValue.Start <= typedValue.End {
			for currentValue := typedValue.Start; ; currentValue++ {
				if (!typedValue.Inclusive && currentValue >= typedValue.End) || (typedValue.Inclusive && currentValue > typedValue.End) {
					break
				}
				result = append(result, big.NewInt(currentValue))
				if currentValue == math.MaxInt64 || currentValue == typedValue.End {
					break
				}
			}
		} else {
			for currentValue := typedValue.Start; ; currentValue-- {
				if (!typedValue.Inclusive && currentValue <= typedValue.End) || (typedValue.Inclusive && currentValue < typedValue.End) {
					break
				}
				result = append(result, big.NewInt(currentValue))
				if currentValue == math.MinInt64 || currentValue == typedValue.End {
					break
				}
			}
		}
		return result, nil
	default:
		return nil, runtimeErr(at, "value of type "+typeName(value)+" is not iterable")
	}
}

func getIndex(object, key Value, at token.Token) (Value, error) {
	switch typedObject := object.(type) {
	case *Array:
		idx, ok := integer(key)
		if !ok || !idx.IsInt64() {
			return nil, runtimeErr(at, "array index must be an integer")
		}
		index := idx.Int64()
		if index < -int64(len(typedObject.Items)) || index >= int64(len(typedObject.Items)) {
			return nil, runtimeErr(at, "array index out of range")
		}
		integerIndex := int(index)
		if integerIndex < 0 {
			integerIndex += len(typedObject.Items)
		}
		if integerIndex < 0 || integerIndex >= len(typedObject.Items) {
			return nil, runtimeErr(at, "array index out of range")
		}
		return typedObject.Items[integerIndex], nil
	case string:
		idx, ok := integer(key)
		if !ok || !idx.IsInt64() {
			return nil, runtimeErr(at, "string index must be an integer")
		}
		runes := []rune(typedObject)
		index := idx.Int64()
		if index < -int64(len(runes)) || index >= int64(len(runes)) {
			return nil, runtimeErr(at, "string index out of range")
		}
		integerIndex := int(index)
		if integerIndex < 0 {
			integerIndex += len(runes)
		}
		if integerIndex < 0 || integerIndex >= len(runes) {
			return nil, runtimeErr(at, "string index out of range")
		}
		return string(runes[integerIndex]), nil
	case map[string]Value:
		return typedObject[display(key)], nil
	default:
		return nil, runtimeErr(at, "value of type "+typeName(object)+" cannot be indexed")
	}
}

// getProperty resolves the common property syntax for maps, instances, modules,
// and native objects. Native methods are wrapped as ordinary callables, which
// lets the parser remain unaware of built-in library types.
func getProperty(interpreter *Interpreter, object Value, name string, at token.Token) (Value, error) {
	switch typedObject := object.(type) {
	case map[string]Value:
		if value, ok := typedObject[name]; ok {
			return value, nil
		}
		if name == "length" {
			return big.NewInt(int64(len(typedObject))), nil
		}
		if name == "get" || name == "set" || name == "contains" || name == "keys" || name == "values" || name == "remove" {
			return boundMapMethod(typedObject, name), nil
		}
		return nil, runtimeErr(at, "map has no key "+name)
	case *Module:
		if strings.HasPrefix(name, "_") {
			return nil, runtimeErr(at, "module member "+name+" is private")
		}
		value, ok := typedObject.Values[name]
		if !ok {
			return nil, runtimeErr(at, "module has no name "+name)
		}
		return value, nil
	case *GoonlangInstance:
		if value, ok := typedObject.Fields[name]; ok {
			return value, nil
		}
		if fn, owner, ok := typedObject.Class.findMethodOwner(name); ok {
			return &BoundMethod{Function: fn, Receiver: typedObject, Owner: owner}, nil
		}
		return nil, runtimeErr(at, typedObject.Class.Name+" has no member "+name)
	case *GoonlangClass:
		if fn, owner, ok := typedObject.findMethodOwner(name); ok {
			return &BoundMethod{Function: fn, Owner: owner}, nil
		}
	case *NativeObject:
		if value, ok := typedObject.Fields[name]; ok {
			return value, nil
		}
		if method, ok := typedObject.Methods[name]; ok {
			return &NativeFunction{Name: typedObject.Kind + "." + name, Call: method}, nil
		}
		return nil, runtimeErr(at, typedObject.Kind+" has no member "+name)
	case *Array:
		if name == "length" {
			return big.NewInt(int64(len(typedObject.Items))), nil
		}
		if name == "push" || name == "pop" || name == "each" || name == "map" || name == "filter" || name == "reduce" || name == "contains" || name == "join" {
			return boundArrayMethod(interpreter, typedObject, name), nil
		}
	case string:
		if name == "length" {
			return big.NewInt(int64(utf8.RuneCountInString(typedObject))), nil
		}
		if strings.Contains(" split replace contains starts_w ends_w trim lower upper ", " "+name+" ") {
			return boundStringMethod(typedObject, name), nil
		}
	case Range:
		if name == "start" {
			return big.NewInt(typedObject.Start), nil
		}
		if name == "end" {
			return big.NewInt(typedObject.End), nil
		}
	}
	return nil, runtimeErr(at, "value of type "+typeName(object)+" has no member "+name)
}

func setProperty(object Value, name string, value Value, at token.Token) error {
	switch typedObject := object.(type) {
	case map[string]Value:
		typedObject[name] = value
		return nil
	case *GoonlangInstance:
		typedObject.Fields[name] = value
		return nil
	case *NativeObject:
		typedObject.Fields[name] = value
		return nil
	default:
		return runtimeErr(at, "properties cannot be assigned on "+typeName(object))
	}
}

func (class *GoonlangClass) findMethodOwner(name string) (*Function, *GoonlangClass, bool) {
	if fn, ok := class.Methods[name]; ok {
		return fn, class, true
	}
	if class.Parent != nil {
		return class.Parent.findMethodOwner(name)
	}
	return nil, nil, false
}

func boundArrayMethod(interpreter *Interpreter, array *Array, name string) Value {
	return &NativeFunction{Name: "Array." + name, Call: func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		need := func(count int) error {
			if len(args) != count {
				return runtimeErr(at, fmt.Sprintf("Array.%s expects %d arguments", name, count))
			}
			return nil
		}
		switch name {
		case "push":
			if err := need(1); err != nil {
				return nil, err
			}
			array.Items = append(array.Items, args[0])
			return big.NewInt(int64(len(array.Items))), nil
		case "pop":
			if err := need(0); err != nil {
				return nil, err
			}
			if len(array.Items) == 0 {
				return nil, nil
			}
			value := array.Items[len(array.Items)-1]
			array.Items = array.Items[:len(array.Items)-1]
			return value, nil
		case "contains":
			if err := need(1); err != nil {
				return nil, err
			}
			for _, item := range array.Items {
				if equal(item, args[0]) {
					return true, nil
				}
			}
			return false, nil
		case "join":
			if err := need(1); err != nil {
				return nil, err
			}
			sep, ok := args[0].(string)
			if !ok {
				return nil, runtimeErr(at, "join separator must be String")
			}
			parts := make([]string, len(array.Items))
			for index, item := range array.Items {
				parts[index] = display(item)
			}
			return strings.Join(parts, sep), nil
		case "each", "map", "filter":
			if err := need(1); err != nil {
				return nil, err
			}
			result := []Value{}
			for _, item := range array.Items {
				callback, err := interpreter.call(args[0], []Value{item}, nil, at)
				if err != nil {
					return nil, err
				}
				if name == "each" {
					continue
				}
				if name == "map" {
					result = append(result, callback)
				} else {
					ok, err := truth(callback, at)
					if err != nil {
						return nil, err
					}
					if ok {
						result = append(result, item)
					}
				}
			}
			if name == "each" {
				return array, nil
			}
			return &Array{Items: result}, nil
		case "reduce":
			if err := need(2); err != nil {
				return nil, err
			}
			acc := args[0]
			for _, item := range array.Items {
				var err error
				acc, err = interpreter.call(args[1], []Value{acc, item}, nil, at)
				if err != nil {
					return nil, err
				}
			}
			return acc, nil
		}
		return nil, runtimeErr(at, "unknown Array method")
	}}
}

func boundMapMethod(hash map[string]Value, name string) Value {
	return &NativeFunction{Name: "Hash." + name, Call: func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		switch name {
		case "get":
			if len(args) < 1 || len(args) > 2 {
				return nil, runtimeErr(at, "Hash.get expects a key and optional default")
			}
			key := display(args[0])
			if value, ok := hash[key]; ok {
				return value, nil
			}
			if len(args) == 2 {
				return args[1], nil
			}
			return nil, nil
		case "set":
			if len(args) != 2 {
				return nil, runtimeErr(at, "Hash.set expects a key and value")
			}
			hash[display(args[0])] = args[1]
			return args[1], nil
		case "contains":
			if len(args) != 1 {
				return nil, runtimeErr(at, "Hash.contains expects one key")
			}
			_, ok := hash[display(args[0])]
			return ok, nil
		case "remove":
			if len(args) != 1 {
				return nil, runtimeErr(at, "Hash.remove expects one key")
			}
			key := display(args[0])
			value, ok := hash[key]
			delete(hash, key)
			if !ok {
				return nil, nil
			}
			return value, nil
		case "keys", "values":
			if len(args) != 0 {
				return nil, runtimeErr(at, "Hash."+name+" expects no arguments")
			}
			keys := make([]string, 0, len(hash))
			for key := range hash {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			values := make([]Value, len(keys))
			for keyIndex, key := range keys {
				if name == "keys" {
					values[keyIndex] = key
				} else {
					values[keyIndex] = hash[key]
				}
			}
			return &Array{Items: values}, nil
		}
		return nil, runtimeErr(at, "unknown Hash method")
	}}
}

func boundStringMethod(receiver, name string) Value {
	return &NativeFunction{Name: "String." + name, Call: func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		want := 1
		if name == "trim" || name == "lower" || name == "upper" {
			want = 0
		}
		if name == "replace" {
			want = 2
		}
		if len(args) != want {
			return nil, runtimeErr(at, fmt.Sprintf("String.%s expects %d argument(s)", name, want))
		}
		arg := ""
		if want > 0 {
			var ok bool
			arg, ok = args[0].(string)
			if !ok {
				return nil, runtimeErr(at, "String."+name+" expects a String argument")
			}
		}
		switch name {
		case "split":
			parts := strings.Split(receiver, arg)
			result := make([]Value, len(parts))
			for partIndex, part := range parts {
				result[partIndex] = part
			}
			return &Array{Items: result}, nil
		case "replace":
			return strings.ReplaceAll(receiver, arg, display(args[1])), nil
		case "contains":
			return strings.Contains(receiver, arg), nil
		case "starts_w":
			return strings.HasPrefix(receiver, arg), nil
		case "ends_w":
			return strings.HasSuffix(receiver, arg), nil
		case "trim":
			return strings.TrimSpace(receiver), nil
		case "lower":
			return strings.ToLower(receiver), nil
		case "upper":
			return strings.ToUpper(receiver), nil
		}
		return nil, runtimeErr(at, "unknown String method")
	}}
}

func (interpreter *Interpreter) interpolate(source string, env *Environment, at token.Token) (string, error) {
	var out strings.Builder
	for pos := 0; pos < len(source); {
		start := strings.Index(source[pos:], "#{")
		if start < 0 {
			out.WriteString(source[pos:])
			break
		}
		start += pos
		out.WriteString(source[pos:start])
		depth, quote, escaped := 1, byte(0), false
		end := start + 2
		for ; end < len(source) && depth > 0; end++ {
			ch := source[end]
			if quote != 0 {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if ch == quote {
					quote = 0
				}
				continue
			}
			if ch == '\'' || ch == '"' {
				quote = ch
				continue
			}
			if ch == '{' {
				depth++
			}
			if ch == '}' {
				depth--
			}
		}
		if depth != 0 {
			return "", runtimeErr(at, "unterminated string interpolation")
		}
		expressionSource := source[start+2 : end-1]
		tokens, err := lexer.Lex("<interpolation>", expressionSource)
		if err != nil {
			return "", err
		}
		program, err := parser.Parse("<interpolation>", tokens)
		if err != nil {
			return "", err
		}
		if len(program.Statements) != 1 {
			return "", runtimeErr(at, "interpolation must contain one expression")
		}
		stmt, ok := program.Statements[0].(*ast.ExprStmt)
		if !ok {
			return "", runtimeErr(at, "interpolation must contain an expression")
		}
		value, err := interpreter.evaluate(stmt.Expression, env)
		if err != nil {
			return "", err
		}
		out.WriteString(display(value))
		pos = end
	}
	return out.String(), nil
}
