// The root entry point makes the learning project easy to run with `go run .`.
package main

import (
	"os"

	"goonlang/internal/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:])) }
