package runtime

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"goonlang/internal/syntax/token"
)

func native(name string, call func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error)) *NativeFunction {
	return &NativeFunction{Name: name, Call: call}
}

func requireArgs(name string, args []Value, min, max int, at token.Token) error {
	if len(args) < min || len(args) > max {
		if min == max {
			return runtimeErr(at, fmt.Sprintf("%s expects %d arguments, got %d", name, min, len(args)))
		}
		return runtimeErr(at, fmt.Sprintf("%s expects between %d and %d arguments, got %d", name, min, max, len(args)))
	}
	return nil
}

// readInputLine keeps one buffered reader for the interpreter so consecutive
// calls preserve bytes that a pipe or redirected stream may return together.
func (interpreter *Interpreter) readInputLine(at token.Token) (string, error) {
	if interpreter.inputReader == nil {
		if interpreter.Input == nil {
			return "", runtimeErr(at, "input stream is not configured")
		}
		interpreter.inputReader = bufio.NewReader(interpreter.Input)
	}

	line, err := interpreter.inputReader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", runtimeErr(at, err.Error())
	}
	if err == io.EOF && line == "" {
		return "", runtimeErr(at, "end of input")
	}

	// Remove only the line ending; spaces entered by the user are data.
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	return line, nil
}

func (interpreter *Interpreter) installBuiltins() {
	interpreter.Globals.Define("puts", native("puts", func(interpreter *Interpreter, args []Value, _ map[string]Value, _ token.Token) (Value, error) {
		for _, value := range args {
			if _, err := fmt.Fprintln(interpreter.Out, display(value)); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}), false)
	interpreter.Globals.Define("print", native("print", func(interpreter *Interpreter, args []Value, _ map[string]Value, _ token.Token) (Value, error) {
		for _, value := range args {
			if _, err := io.WriteString(interpreter.Out, display(value)); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}), false)
	interpreter.Globals.Define("gets", native("gets", func(interpreter *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("gets", args, 0, 0, at); err != nil {
			return nil, err
		}
		return interpreter.readInputLine(at)
	}), false)
	interpreter.Globals.Define("len", native("len", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("len", args, 1, 1, at); err != nil {
			return nil, err
		}
		switch typedValue := args[0].(type) {
		case string:
			return big.NewInt(int64(len([]rune(typedValue)))), nil
		case *Array:
			return big.NewInt(int64(len(typedValue.Items))), nil
		case map[string]Value:
			return big.NewInt(int64(len(typedValue))), nil
		default:
			return nil, runtimeErr(at, "len expects String, Array, or Hash")
		}
	}), false)
	interpreter.Globals.Define("str", native("str", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("str", args, 1, 1, at); err != nil {
			return nil, err
		}
		return display(args[0]), nil
	}), false)
	interpreter.Globals.Define("int", native("int", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("int", args, 1, 1, at); err != nil {
			return nil, err
		}
		if integerValue, ok := integer(args[0]); ok {
			return integerValue, nil
		}
		if text, ok := args[0].(string); ok {
			parsedInteger, ok := new(big.Int).SetString(strings.TrimSpace(text), 10)
			if ok {
				return parsedInteger, nil
			}
		}
		return nil, runtimeErr(at, "int cannot convert "+typeName(args[0]))
	}), false)
	interpreter.Globals.Define("float", native("float", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("float", args, 1, 1, at); err != nil {
			return nil, err
		}
		if numberValue, ok := number(args[0]); ok {
			return numberValue, nil
		}
		if text, ok := args[0].(string); ok {
			parsedNumber, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
			if err == nil {
				return parsedNumber, nil
			}
		}
		return nil, runtimeErr(at, "float cannot convert "+typeName(args[0]))
	}), false)
	interpreter.Globals.Define("type", native("type", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("type", args, 1, 1, at); err != nil {
			return nil, err
		}
		return typeName(args[0]), nil
	}), false)
	interpreter.Globals.Define("assert", native("assert", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("assert", args, 1, 2, at); err != nil {
			return nil, err
		}
		ok, err := truth(args[0], at)
		if err != nil {
			return nil, err
		}
		if ok {
			return true, nil
		}
		message := "assertion failed"
		if len(args) == 2 {
			message = display(args[1])
		}
		return nil, runtimeErr(at, message)
	}), false)
	interpreter.Globals.Define("read", native("read", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("read", args, 1, 1, at); err != nil {
			return nil, err
		}
		path, ok := args[0].(string)
		if !ok {
			return nil, runtimeErr(at, "read path must be String")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return string(data), nil
	}), false)
	interpreter.Globals.Define("write", native("write", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("write", args, 2, 2, at); err != nil {
			return nil, err
		}
		path, ok := args[0].(string)
		if !ok {
			return nil, runtimeErr(at, "write path must be String")
		}
		if err := os.WriteFile(path, []byte(display(args[1])), 0o644); err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return nil, nil
	}), false)
	interpreter.Globals.Define("env", native("env", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("env", args, 1, 2, at); err != nil {
			return nil, err
		}
		key, ok := args[0].(string)
		if !ok {
			return nil, runtimeErr(at, "env name must be String")
		}
		if value, exists := os.LookupEnv(key); exists {
			return value, nil
		}
		if len(args) == 2 {
			return args[1], nil
		}
		return nil, nil
	}), false)
	for _, keyword := range []string{"true", "false", "nil"} {
		_ = keyword
	} // Literals are emitted directly by the parser.
	interpreter.Globals.Define("ARGS", &Array{Items: []Value{}}, true)
}

func (interpreter *Interpreter) SetArgs(args []string) {
	values := make([]Value, len(args))
	for argumentIndex, arg := range args {
		values[argumentIndex] = arg
	}
	interpreter.Globals.Define("ARGS", &Array{Items: values}, true)
}

func (interpreter *Interpreter) installStandardModules() {
	// Standard modules are native-backed values in the same namespace as source
	// modules. Language code imports them with the same get/from syntax.
	interpreter.stdModules["json"] = jsonModule()
	interpreter.stdModules["math"] = mathModule()
	interpreter.stdModules["io"] = ioModule()
	interpreter.stdModules["time"] = timeModule()
	interpreter.stdModules["path"] = pathModule()
	interpreter.stdModules["os"] = osModule()
	interpreter.stdModules["net.http"] = interpreter.httpModule()
}

func jsonModule() *Module {
	return &Module{Values: map[string]Value{
		"parse": native("json.parse", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("json.parse", args, 1, 1, at); err != nil {
				return nil, err
			}
			text, ok := args[0].(string)
			if !ok {
				return nil, runtimeErr(at, "json.parse expects String")
			}
			decoder := json.NewDecoder(strings.NewReader(text))
			decoder.UseNumber()
			var raw any
			if err := decoder.Decode(&raw); err != nil {
				return nil, runtimeErr(at, err.Error())
			}
			return fromJSON(raw)
		}),
		"stringify": native("json.stringify", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("json.stringify", args, 1, 1, at); err != nil {
				return nil, err
			}
			data, err := json.Marshal(toJSON(args[0]))
			if err != nil {
				return nil, runtimeErr(at, err.Error())
			}
			return string(data), nil
		}),
	}}
}

func fromJSON(value any) (Value, error) {
	switch typedValue := value.(type) {
	case nil, bool, string:
		return typedValue, nil
	case json.Number:
		if integer, ok := new(big.Int).SetString(string(typedValue), 10); ok {
			return integer, nil
		}
		number, err := typedValue.Float64()
		return number, err
	case []any:
		items := make([]Value, len(typedValue))
		for key, child := range typedValue {
			converted, err := fromJSON(child)
			if err != nil {
				return nil, err
			}
			items[key] = converted
		}
		return &Array{Items: items}, nil
	case map[string]any:
		result := map[string]Value{}
		for key, child := range typedValue {
			converted, err := fromJSON(child)
			if err != nil {
				return nil, err
			}
			result[key] = converted
		}
		return result, nil
	default:
		return nil, fmt.Errorf("unsupported JSON value %T", value)
	}
}

func toJSON(value Value) any {
	switch typedValue := value.(type) {
	case *Array:
		out := make([]any, len(typedValue.Items))
		for index, item := range typedValue.Items {
			out[index] = toJSON(item)
		}
		return out
	case map[string]Value:
		out := map[string]any{}
		for key, item := range typedValue {
			out[key] = toJSON(item)
		}
		return out
	case *big.Int:
		return json.Number(typedValue.String())
	case Range:
		return map[string]any{"start": typedValue.Start, "end": typedValue.End, "inclusive": typedValue.Inclusive}
	case *Function, *NativeFunction, *BoundMethod, *GoonlangClass, *GoonlangInstance:
		return display(value)
	default:
		return value
	}
}

func mathModule() *Module {
	values := map[string]Value{
		"pi": math.Pi,
		"sqrt": native("math.sqrt", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("math.sqrt", args, 1, 1, at); err != nil {
				return nil, err
			}
			numberValue, ok := number(args[0])
			if !ok || numberValue < 0 {
				return nil, runtimeErr(at, "math.sqrt expects a non-negative number")
			}
			return math.Sqrt(numberValue), nil
		}),
		"abs": native("math.abs", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("math.abs", args, 1, 1, at); err != nil {
				return nil, err
			}
			if integerValue, ok := integer(args[0]); ok {
				return new(big.Int).Abs(integerValue), nil
			}
			if numberValue, ok := number(args[0]); ok {
				return math.Abs(numberValue), nil
			}
			return nil, runtimeErr(at, "math.abs expects a number")
		}),
		"pow": native("math.pow", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("math.pow", args, 2, 2, at); err != nil {
				return nil, err
			}
			firstNumber, ok1 := number(args[0])
			secondNumber, ok2 := number(args[1])
			if !ok1 || !ok2 {
				return nil, runtimeErr(at, "math.pow expects numbers")
			}
			return math.Pow(firstNumber, secondNumber), nil
		}),
		"floor": native("math.floor", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("math.floor", args, 1, 1, at); err != nil {
				return nil, err
			}
			numberValue, ok := number(args[0])
			if !ok {
				return nil, runtimeErr(at, "math.floor expects a number")
			}
			return math.Floor(numberValue), nil
		}),
		"ceil": native("math.ceil", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("math.ceil", args, 1, 1, at); err != nil {
				return nil, err
			}
			numberValue, ok := number(args[0])
			if !ok {
				return nil, runtimeErr(at, "math.ceil expects a number")
			}
			return math.Ceil(numberValue), nil
		}),
	}
	return &Module{Values: values}
}

func ioModule() *Module {
	read := native("io.read", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("io.read", args, 1, 1, at); err != nil {
			return nil, err
		}
		filePath, ok := args[0].(string)
		if !ok {
			return nil, runtimeErr(at, "io.read path must be String")
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return string(data), nil
	})
	write := native("io.write", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("io.write", args, 2, 2, at); err != nil {
			return nil, err
		}
		filePath, ok := args[0].(string)
		if !ok {
			return nil, runtimeErr(at, "io.write path must be String")
		}
		if err := os.WriteFile(filePath, []byte(display(args[1])), 0o644); err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return nil, nil
	})
	// File objects implement the same enter/exit protocol consumed by `with`,
	// so cleanup happens even when a Goonlang block returns or raises an error.
	open := native("io.open", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("io.open", args, 1, 2, at); err != nil {
			return nil, err
		}
		path, ok := args[0].(string)
		if !ok {
			return nil, runtimeErr(at, "io.open path must be String")
		}
		mode := "r"
		if len(args) == 2 {
			mode, ok = args[1].(string)
			if !ok {
				return nil, runtimeErr(at, "io.open mode must be String")
			}
		}
		flags := 0
		switch mode {
		case "r":
			flags = os.O_RDONLY
		case "w":
			flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		case "a":
			flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		case "rw":
			flags = os.O_CREATE | os.O_RDWR
		default:
			return nil, runtimeErr(at, "io.open mode must be r, w, a, or rw")
		}
		file, err := os.OpenFile(path, flags, 0o644)
		if err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		obj := &NativeObject{Kind: "File", Fields: map[string]Value{"path": path, "mode": mode}, Methods: map[string]func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error){}}
		obj.Methods["enter"] = func(_ *Interpreter, args []Value, _ map[string]Value, callAt token.Token) (Value, error) {
			if err := requireArgs("File.enter", args, 0, 0, callAt); err != nil {
				return nil, err
			}
			return obj, nil
		}
		obj.Methods["read"] = func(_ *Interpreter, args []Value, _ map[string]Value, callAt token.Token) (Value, error) {
			if err := requireArgs("File.read", args, 0, 0, callAt); err != nil {
				return nil, err
			}
			data, err := io.ReadAll(file)
			if err != nil {
				return nil, runtimeErr(callAt, err.Error())
			}
			return string(data), nil
		}
		obj.Methods["write"] = func(_ *Interpreter, args []Value, _ map[string]Value, callAt token.Token) (Value, error) {
			if err := requireArgs("File.write", args, 1, 1, callAt); err != nil {
				return nil, err
			}
			count, err := io.WriteString(file, display(args[0]))
			if err != nil {
				return nil, runtimeErr(callAt, err.Error())
			}
			return big.NewInt(int64(count)), nil
		}
		closeFile := func(callAt token.Token) error {
			if err := file.Close(); err != nil && err != os.ErrClosed {
				return runtimeErr(callAt, err.Error())
			}
			return nil
		}
		obj.Methods["close"] = func(_ *Interpreter, args []Value, _ map[string]Value, callAt token.Token) (Value, error) {
			if err := requireArgs("File.close", args, 0, 0, callAt); err != nil {
				return nil, err
			}
			return nil, closeFile(callAt)
		}
		obj.Methods["exit"] = func(_ *Interpreter, args []Value, _ map[string]Value, callAt token.Token) (Value, error) {
			if err := requireArgs("File.exit", args, 1, 1, callAt); err != nil {
				return nil, err
			}
			return false, closeFile(callAt)
		}
		return obj, nil
	})
	return &Module{Values: map[string]Value{"read": read, "write": write, "open": open}}
}

func pathModule() *Module {
	stringArgs := func(name string, args []Value, at token.Token, min, max int) ([]string, error) {
		if err := requireArgs(name, args, min, max, at); err != nil {
			return nil, err
		}
		values := make([]string, len(args))
		for argumentIndex, value := range args {
			text, ok := value.(string)
			if !ok {
				return nil, runtimeErr(at, name+" arguments must be String")
			}
			values[argumentIndex] = text
		}
		return values, nil
	}
	return &Module{Values: map[string]Value{
		"join": native("path.join", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			values, err := stringArgs("path.join", args, at, 1, 64)
			if err != nil {
				return nil, err
			}
			return filepath.Join(values...), nil
		}),
		"base": native("path.base", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			values, err := stringArgs("path.base", args, at, 1, 1)
			if err != nil {
				return nil, err
			}
			return filepath.Base(values[0]), nil
		}),
		"dir": native("path.dir", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			values, err := stringArgs("path.dir", args, at, 1, 1)
			if err != nil {
				return nil, err
			}
			return filepath.Dir(values[0]), nil
		}),
		"ext": native("path.ext", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			values, err := stringArgs("path.ext", args, at, 1, 1)
			if err != nil {
				return nil, err
			}
			return filepath.Ext(values[0]), nil
		}),
		"abs": native("path.abs", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			values, err := stringArgs("path.abs", args, at, 1, 1)
			if err != nil {
				return nil, err
			}
			path, err := filepath.Abs(values[0])
			if err != nil {
				return nil, runtimeErr(at, err.Error())
			}
			return path, nil
		}),
	}}
}

func osModule() *Module {
	return &Module{Values: map[string]Value{
		"cwd": native("os.cwd", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("os.cwd", args, 0, 0, at); err != nil {
				return nil, err
			}
			path, err := os.Getwd()
			if err != nil {
				return nil, runtimeErr(at, err.Error())
			}
			return path, nil
		}),
		"exists": native("os.exists", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("os.exists", args, 1, 1, at); err != nil {
				return nil, err
			}
			path, ok := args[0].(string)
			if !ok {
				return nil, runtimeErr(at, "os.exists path must be String")
			}
			_, err := os.Stat(path)
			return err == nil, nil
		}),
		"mkdir": native("os.mkdir", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("os.mkdir", args, 1, 1, at); err != nil {
				return nil, err
			}
			path, ok := args[0].(string)
			if !ok {
				return nil, runtimeErr(at, "os.mkdir path must be String")
			}
			if err := os.MkdirAll(path, 0o755); err != nil {
				return nil, runtimeErr(at, err.Error())
			}
			return nil, nil
		}),
	}}
}

func timeModule() *Module {
	return &Module{Values: map[string]Value{
		"now": native("time.now", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("time.now", args, 0, 0, at); err != nil {
				return nil, err
			}
			return time.Now().UTC().Format(time.RFC3339Nano), nil
		}),
		"sleep": native("time.sleep", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if err := requireArgs("time.sleep", args, 1, 1, at); err != nil {
				return nil, err
			}
			integerValue, ok := integer(args[0])
			if !ok || !integerValue.IsInt64() {
				return nil, runtimeErr(at, "time.sleep expects milliseconds as an Int")
			}
			time.Sleep(time.Duration(integerValue.Int64()) * time.Millisecond)
			return nil, nil
		}),
	}}
}
