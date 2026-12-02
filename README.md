# Goonlang

Goonlang is a brace-based, dynamically typed language and interpreter. The first
release is an executable language foundation: it has a lexer, Pratt parser,
source-located diagnostics, lexical closures, mutable collections, file modules,
and a native HTTP server module. It is written in Go, while Goonlang programs use
the `.goon` extension.

The design document is treated as a source of language ideas. Where it left
decisions open, this implementation makes these choices:

- Braces are required for function, conditional, loop, type, and exception blocks.
- The proposed words are reserved, including `ne` for inequality and `ret` for
  explicit return. New names cannot shadow them.
- `true` is the only true condition value. `false` and `nil` are false; other
  condition values produce an error.
- Types and function annotations are parsed but are not checked yet.
- Async functions currently execute synchronously; `await` evaluates its value.

## Build and run

Install Go 1.23 or newer, then run these commands from this directory:

```powershell
go build -o goonlang.exe .
.\goonlang.exe run examples\hello.goon
.\goonlang.exe check examples\api\main.goon
.\goonlang.exe -v
```

Or run without building an executable:

```powershell
go run . run examples/hello.goon
```

## Language sketch

```goonlang
get math

fn square(value: Int) -> Int {
    value * value
}

numbers = [1, 2, 3]
doubled = numbers.map(fn(n) = n * 2)

if doubled.length == 3 {
    puts "The square root of #{math.sqrt(square(9))} is 3"
} else {
    puts "Unexpected result"
}
```

The runtime supports arbitrary-precision integer literals and arithmetic,
floating-point numbers, interpolated strings, arrays, hashes, tuples (stored as
arrays), ranges, named and default arguments, closures, classes with single
inheritance, loops, `match`, exceptions, and collection methods. `and`/`or` and
`&&`/`||` are accepted; `not` and `!` are unary negation. `..` is inclusive and
`...` is exclusive.

The core syntax includes every reserved word in the design proposal. `yield`
collects yielded values into an array when a generator function is called;
`with resource as name { ... }` calls the resource's `enter()` and `exit(error)`
methods to bracket the block. Async functions remain synchronous in this alpha.

## Multiple files

`get helpers` loads `helpers.goon` next to the importing file. Dotted module
names map to folders (`get app.routes` searches for `app/routes.goon` and
`app/routes/main.goon`). The same lookup is tried from the entry file's
directory. A module runs once and its public names (names not starting with
`_`) are available through the returned module value.

```goonlang
get helpers as h
from helpers get multiply as times

puts h.area(4)
puts times(6, 7)
```

## HTTP APIs

`net.http` provides a small standard-library HTTP server. Route handlers receive
a request and response object. Paths accept `{name}` and `:name` parameters.

```goonlang
get net.http as http

app = http.Server()
app.get("/health", fn(req, res) {
    res.json({status: "ok"})
})
app.post("/echo", fn(req, res) {
    res.json({echo: req.json()})
})
app.listen(8080)
```

Requests expose `method`, `path`, `query`, `headers`, `body`, and `params`, as
well as `param(name)`, `header(name)`, and `json()`. Responses provide
`status(code)`, `header(name, value)`, `send(value)`, and `json(value)`. Servers
also provide `put`, `patch`, `delete`, `route`, and `use` for middleware.

## Standard modules

- `math`: `pi`, `sqrt`, `abs`, `pow`, `floor`, and `ceil`
- `json`: `parse` and `stringify`
- `io`: `read`, `write`, and `open` (file objects support `with`)
- `path`: path joining and inspection helpers
- `os`: current directory, existence checks, and directory creation
- `time`: `now` and `sleep` (sleep accepts milliseconds)
- `net.http`: `Server`

Global helpers include `puts`, `print`, `gets`, `len`, `str`, `int`, `float`,
`type`, `assert`, `read`, `write`, and `env`. `gets()` reads one line from
standard input and returns it without the line ending. Use `print` first when
you want to show a prompt. Program arguments are available in `ARGS`.

```goonlang
print "What is your name? "
name = gets()
puts "Hello, #{name}!"
```

## License

Goonlang is distributed under the GNU General Public License v3.0. See [LICENSE](LICENSE).

## Current boundaries

This alpha is an interpreter, not a bytecode compiler. Static type checking,
package manifests, dependency management, LSP/debugger tooling, true async I/O,
traits, enums, generator semantics, and a complete production standard library
are not implemented yet. The module and native-library interfaces are designed
so those parts can be added without changing the brace-based core grammar.
