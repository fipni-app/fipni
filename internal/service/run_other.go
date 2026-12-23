//go:build !windows

package service

import "context"

// Main runs Fipni until it is done. The system starts the service like any other program
// here, and stops it with a signal.
func Main(run func(context.Context) int) int { return byHand(run) }
