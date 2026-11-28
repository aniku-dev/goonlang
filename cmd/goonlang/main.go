// Command goonlang is the conventional cmd/ entry point. The repository root uses
// the same CLI package so both `go run .` and `go run ./cmd/goonlang` stay aligned.
package main

import (
	"os"

	"goonlang/internal/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:])) }
