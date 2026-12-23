// Command fipni is the Fipni server and its command-line tool.
//
// This file only connects the program to the operating system. The commands
// themselves live in internal/cli, where tests can reach them.
package main

import (
	"context"
	"os"

	"github.com/fipni-app/fipni/internal/cli"
	"github.com/fipni-app/fipni/internal/service"
)

func main() {
	// As a service on Windows, what is said goes to a file. So where it goes is asked in
	// here, and not before.
	os.Exit(service.Main(func(ctx context.Context) int {
		return cli.Run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	}))
}
