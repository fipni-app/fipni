//go:build !windows

package service

import "context"

// waitEnded has nothing to wait for: only Windows counts a service as stopped a
// moment before its program has ended.
func (w *scm) waitEnded(context.Context) error { return nil }
