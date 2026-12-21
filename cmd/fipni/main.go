// Command fipni is the Fipni server and its command-line tool.
//
// This file only connects the program to the operating system. The commands
// themselves live in internal/cli, where tests can reach them.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/fipni-app/fipni/internal/cli"
)

func main() {
	// Ctrl+C or a normal stop request ends the server cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
