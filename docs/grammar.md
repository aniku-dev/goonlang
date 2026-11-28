# Goonlang alpha grammar and semantics

The runtime uses a hand-written lexer, recursive-descent statement parser, and
Pratt expression parser. This document records the grammar implemented in this
alpha so examples remain consistent as the interpreter grows.

## Blocks and statements

Every block uses braces. Newlines and semicolons separate statements; spaces
and indentation do not affect scope.

```ebnf
program       = { statement } ;
block         = "{" { statement } "}" ;
function      = ["async"] "fn" identifier "(" [parameters] ")" ["->" type],
                ( block | "=" expression ) ;
if-statement  = "if" expression block { "eif" expression block },
                ["else" block] ;
for-statement = "for" identifier "in" expression block ;
while         = "while" expression block ;
return        = "ret" [expression] ;
import        = "get" module ["as" identifier]
              | "from" module "get" identifier ["as" identifier] ;
with          = "with" expression ["as" identifier] block ;
yield         = "yield" [expression] ;
```

The lexer emits `NEWLINE` tokens, but the parser treats indentation as ordinary
whitespace. Braces therefore have one meaning in statement position; inside an
expression they also delimit a hash literal.

## Expression precedence

From lowest to highest:

1. `or`, `||`
2. `and`, `&&`
3. `==`, `ne`
4. `<`, `<=`, `>`, `>=`, `in`
5. `..`, `...`
6. `|`
7. `^`
8. `&`
9. `<<`, `>>`
10. `+`, `-`
11. `*`, `/`, `//`, `%`
12. `**` (right associative)
13. unary `!`, `not`, `+`, `-`, `await`
14. calls, property access, and indexing

Assignment is a statement. Integer literals use arbitrary-precision arithmetic;
`/` produces a float, while `//` produces integer division for integer inputs.
Conditions accept only booleans and `nil`.

## Scope and functions

Names resolve through lexical parent scopes. Assigning an existing name updates
the nearest scope containing it; assigning a new name creates it in the current
scope. Closures retain their defining environment. Functions return the final
expression in their body, or use `ret` for an early return. Default arguments
are evaluated when a call omits that argument.

## Module loading

Imports search beside the importing module, then beside the entry file. For a
dotted module name, the loader checks a folder-based `.goon` path, a folder's
`main.goon`, and literal dotted filenames. Modules are cached before their
body is evaluated, so cyclic imports terminate; a cycle sees exports initialized
up to that point. Names beginning with `_` are module-private by convention.

## Reserved vocabulary

`fn ret if else eif for while in stop next typ me super get from as try catch
final raise async await yield match case with true false nil and or not const`

`yield` is collected eagerly: calling a function that contains a yield returns
an array of its yielded values. `with` calls `enter()` before its block and
`exit(error)` afterward; returning true from `exit` suppresses a runtime error.
Type annotations are accepted syntactically and intentionally have no runtime
enforcement in this dynamic alpha.
