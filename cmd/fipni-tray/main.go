// Command fipni-tray is the icon that shows whether Fipni runs, opens its web page, and turns
// it on and off. It is a program of its own, with nothing in it that a server needs.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/fipni-app/fipni/internal/tray"
)

func main() {
	// A person may close the terminal that they started it from. The icon stays.
	signal.Ignore(syscall.SIGHUP)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := tray.Main(ctx, os.Args[1:], os.Getenv, os.Stderr)
	stop()
	os.Exit(code)
}
