package runtime

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"goonlang/internal/syntax/token"
)

type httpRoute struct {
	Method  string
	Pattern string
	Handler Value
}
type httpServer struct {
	interpreter *Interpreter
	routes      []httpRoute
	middleware  []Value
}

func (interpreter *Interpreter) httpModule() *Module {
	serverFactory := native("http.Server", func(interpreter *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if err := requireArgs("http.Server", args, 0, 0, at); err != nil {
			return nil, err
		}
		return newHTTPServer(interpreter), nil
	})
	return &Module{Values: map[string]Value{
		"Server": serverFactory,
		"server": serverFactory,
		"status": map[string]Value{"ok": int64(200), "created": int64(201), "no_content": int64(204), "bad_request": int64(400), "not_found": int64(404), "internal_error": int64(500)},
	}}
}

func newHTTPServer(interpreter *Interpreter) *NativeObject {
	server := &httpServer{interpreter: interpreter}
	obj := &NativeObject{Kind: "HTTPServer", Fields: map[string]Value{}, Methods: map[string]func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error){}}
	register := func(method string) func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error) {
		return func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
			if len(args) != 2 {
				return nil, runtimeErr(at, "http route registration expects path and handler")
			}
			path, ok := args[0].(string)
			if !ok {
				return nil, runtimeErr(at, "route path must be String")
			}
			if !isCallable(args[1]) {
				return nil, runtimeErr(at, "route handler must be a function")
			}
			server.routes = append(server.routes, httpRoute{Method: method, Pattern: path, Handler: args[1]})
			return obj, nil
		}
	}
	obj.Methods["get"] = register("GET")
	obj.Methods["post"] = register("POST")
	obj.Methods["put"] = register("PUT")
	obj.Methods["patch"] = register("PATCH")
	obj.Methods["delete"] = register("DELETE")
	obj.Methods["route"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 3 {
			return nil, runtimeErr(at, "route expects method, path, and handler")
		}
		method, ok1 := args[0].(string)
		path, ok2 := args[1].(string)
		if !ok1 || !ok2 || !isCallable(args[2]) {
			return nil, runtimeErr(at, "route expects String method, String path, and function handler")
		}
		server.routes = append(server.routes, httpRoute{Method: strings.ToUpper(method), Pattern: path, Handler: args[2]})
		return obj, nil
	}
	obj.Methods["use"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 1 || !isCallable(args[0]) {
			return nil, runtimeErr(at, "use expects one middleware function")
		}
		server.middleware = append(server.middleware, args[0])
		return obj, nil
	}
	obj.Methods["listen"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 1 {
			return nil, runtimeErr(at, "listen expects a port number")
		}
		port, ok := integer(args[0])
		if !ok || !port.IsInt64() || port.Int64() < 0 || port.Int64() > 65535 {
			return nil, runtimeErr(at, "port must be an integer from 0 to 65535")
		}
		address := ":" + strconv.FormatInt(port.Int64(), 10)
		fmt.Fprintf(server.interpreter.Out, "Goonlang API listening on %s\n", address)
		if err := http.ListenAndServe(address, server); err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return nil, nil
	}
	return obj
}

func isCallable(value Value) bool {
	switch value.(type) {
	case *Function, *NativeFunction, *BoundMethod:
		return true
	}
	return false
}

func (server *httpServer) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	// The VM currently uses ordinary Go maps for lexical environments. Serialize
	// handler execution until a VM with request-local scheduling is introduced.
	server.interpreter.httpMu.Lock()
	defer server.interpreter.httpMu.Unlock()
	tracker := &responseTracker{ResponseWriter: writer}
	if err := server.dispatch(tracker, request); err != nil {
		if !tracker.sent {
			http.Error(tracker, err.Error(), http.StatusInternalServerError)
		}
	}
}

// responseState tracks whether a handler has written headers. A request-local
// wrapper prevents a runtime failure from attempting to send a second status.
type responseTracker struct {
	http.ResponseWriter
	sent bool
}

func (response *responseTracker) WriteHeader(status int) {
	if response.sent {
		return
	}
	response.sent = true
	response.ResponseWriter.WriteHeader(status)
}
func (response *responseTracker) Write(data []byte) (int, error) {
	if !response.sent {
		response.WriteHeader(http.StatusOK)
	}
	return response.ResponseWriter.Write(data)
}
func (server *httpServer) dispatch(writer http.ResponseWriter, request *http.Request) error {
	tracker, ok := writer.(*responseTracker)
	if !ok {
		tracker = &responseTracker{ResponseWriter: writer}
	}
	// Route resolution is intentionally small and deterministic: registration
	// order wins, method matching is exact, and each successful match creates a
	// request-local parameter map for the handler.
	params := map[string]Value{}
	var route *httpRoute
	for idx := range server.routes {
		candidate := &server.routes[idx]
		if candidate.Method != request.Method && candidate.Method != "*" {
			continue
		}
		if values, ok := matchHTTPPath(candidate.Pattern, request.URL.Path); ok {
			route = candidate
			params = values
			break
		}
	}
	requestObject := newHTTPRequest(request, params)
	responseObject := newHTTPResponse(tracker)
	var run func(int) error
	run = func(index int) error {
		if index < len(server.middleware) {
			next := native("http.next", func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
				if len(args) != 0 {
					return nil, runtimeErr(at, "next expects no arguments")
				}
				return nil, run(index + 1)
			})
			_, err := server.interpreter.call(server.middleware[index], []Value{requestObject, responseObject, next}, nil, token.Token{})
			return err
		}
		if route == nil {
			http.NotFound(tracker, request)
			return nil
		}
		_, err := server.interpreter.call(route.Handler, []Value{requestObject, responseObject}, nil, token.Token{})
		return err
	}
	if err := run(0); err != nil {
		return err
	}
	if !tracker.sent {
		tracker.WriteHeader(http.StatusNoContent)
	}
	return nil
}

func matchHTTPPath(pattern, actual string) (map[string]Value, bool) {
	want := strings.Split(strings.Trim(pattern, "/"), "/")
	have := strings.Split(strings.Trim(actual, "/"), "/")
	if pattern == "/" && actual == "/" {
		return map[string]Value{}, true
	}
	if len(want) != len(have) {
		return nil, false
	}
	params := map[string]Value{}
	for segmentIndex, part := range want {
		if strings.HasPrefix(part, ":") {
			params[strings.TrimPrefix(part, ":")] = have[segmentIndex]
			continue
		}
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			params[strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}")] = have[segmentIndex]
			continue
		}
		if part != have[segmentIndex] {
			return nil, false
		}
	}
	return params, true
}

func newHTTPRequest(request *http.Request, params map[string]Value) *NativeObject {
	// Snapshot request metadata into Goonlang-native maps/arrays. Reading the body is
	// capped so a single request cannot force an unbounded allocation.
	query := map[string]Value{}
	for key, values := range request.URL.Query() {
		if len(values) == 1 {
			query[key] = values[0]
		} else {
			items := make([]Value, len(values))
			for valueIndex, value := range values {
				items[valueIndex] = value
			}
			query[key] = &Array{Items: items}
		}
	}
	headers := map[string]Value{}
	for key, values := range request.Header {
		if len(values) == 1 {
			headers[strings.ToLower(key)] = values[0]
		} else {
			items := make([]Value, len(values))
			for valueIndex, value := range values {
				items[valueIndex] = value
			}
			headers[strings.ToLower(key)] = &Array{Items: items}
		}
	}
	body, _ := io.ReadAll(io.LimitReader(request.Body, 10<<20))
	obj := &NativeObject{Kind: "HTTPRequest", Fields: map[string]Value{"method": request.Method, "path": request.URL.Path, "query": query, "headers": headers, "body": string(body), "params": params}, Methods: map[string]func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error){}}
	obj.Methods["param"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 1 {
			return nil, runtimeErr(at, "request.param expects a name")
		}
		key, ok := args[0].(string)
		if !ok {
			return nil, runtimeErr(at, "parameter name must be String")
		}
		return params[key], nil
	}
	obj.Methods["json"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 0 {
			return nil, runtimeErr(at, "request.json expects no arguments")
		}
		decoder := json.NewDecoder(strings.NewReader(string(body)))
		decoder.UseNumber()
		var raw any
		if err := decoder.Decode(&raw); err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		result, err := fromJSON(raw)
		if err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return result, nil
	}
	obj.Methods["header"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 1 {
			return nil, runtimeErr(at, "request.header expects a name")
		}
		return headers[strings.ToLower(display(args[0]))], nil
	}
	return obj
}

func newHTTPResponse(writer http.ResponseWriter) *NativeObject {
	// The status value stays in this request-local closure until send/json writes
	// headers, allowing status(...).json(...) to compose naturally.
	status := http.StatusOK
	obj := &NativeObject{Kind: "HTTPResponse", Fields: map[string]Value{"status_code": int64(status)}, Methods: map[string]func(*Interpreter, []Value, map[string]Value, token.Token) (Value, error){}}
	obj.Methods["status"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 1 {
			return nil, runtimeErr(at, "response.status expects a status code")
		}
		code, ok := integer(args[0])
		if !ok || !code.IsInt64() || code.Int64() < 100 || code.Int64() > 599 {
			return nil, runtimeErr(at, "invalid HTTP status code")
		}
		status = int(code.Int64())
		obj.Fields["status_code"] = int64(status)
		return obj, nil
	}
	obj.Methods["header"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 2 {
			return nil, runtimeErr(at, "response.header expects name and value")
		}
		writer.Header().Set(display(args[0]), display(args[1]))
		return obj, nil
	}
	obj.Methods["send"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 1 {
			return nil, runtimeErr(at, "response.send expects one value")
		}
		writer.WriteHeader(status)
		_, err := io.WriteString(writer, display(args[0]))
		if err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return obj, nil
	}
	obj.Methods["json"] = func(_ *Interpreter, args []Value, _ map[string]Value, at token.Token) (Value, error) {
		if len(args) != 1 {
			return nil, runtimeErr(at, "response.json expects one value")
		}
		writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		writer.WriteHeader(status)
		data, err := json.Marshal(toJSON(args[0]))
		if err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		if _, err = writer.Write(data); err != nil {
			return nil, runtimeErr(at, err.Error())
		}
		return obj, nil
	}
	return obj
}
