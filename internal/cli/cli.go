// Package cli defines command-line behavior separately from the interpreter
// and executable entry points, so the repository root and cmd/goonlang can share
// exactly the same flags and diagnostics.
package cli

import (
	"errors"
	"fmt"
	"os"

	"goonlang/internal/runtime"
	"goonlang/internal/syntax/lexer"
	"goonlang/internal/syntax/parser"
)

const version = "0.1.0-alpha"

// Run dispatches the CLI and returns a process exit code. -v and --version
// intentionally share the same behavior to retain the user's short flag.
func Run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	command := args[0]
	if command == "--version" || command == "version" || command == "-v" {
		fmt.Println("Goonlang", version)
		return 0
	}
	if command == "help" || command == "--help" || command == "-h" {
		usage()
		return 0
	}
	if command != "run" && command != "check" {
		args = append([]string{"run"}, args...)
		command = "run"
	}
	if len(args) < 2 {
		usage()
		return 2
	}
	path := args[1]
	if command == "check" {
		source, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		tokens, err := lexer.Lex(path, string(source))
		if err == nil {
			_, err = parser.Parse(path, tokens)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("%s: syntax OK\n", path)
		return 0
	}
	interpreter := runtime.New(os.Stdout, os.Stderr, path)
	if len(args) > 2 {
		interpreter.SetArgs(args[2:])
	}
	if err := interpreter.RunFile(path); err != nil {
		var runtimeError *runtime.RuntimeError
		if errors.As(err, &runtimeError) {
			fmt.Fprintf(os.Stderr, "%s:%d:%d: runtime error: %s\n", path, runtimeError.Token.Line, runtimeError.Token.Column, runtimeError.Message)
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	return 0
}

func usage() {
	fmt.Println("Goonlang " + version + `

Usage:
  goonlang run <file.goon> [arguments...]
  goonlang check <file.goon>
  goonlang -v | --version

Run a Goonlang program or check its syntax. Imports load other .goon files.`)
}
