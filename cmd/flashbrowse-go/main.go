// Command flashbrowse-go forwards its arguments to the native flashbrowse CLI.
//
// It is the executable counterpart of the package: `flashbrowse-go mcp` is a
// usable MCP server entry point, and `flashbrowse-go open example.com` prints
// what the native command prints. The exit code is the child's.
package main

import (
	"context"
	"os"

	flashbrowse "github.com/nhrbuilds/flashbrowse-go"
)

func main() {
	os.Exit(flashbrowse.Main(context.Background(), os.Args[1:], os.Stderr))
}
