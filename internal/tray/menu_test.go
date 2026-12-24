//go:build linux || windows

package tray

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// The library can wait for ever for a place. A person who stops the icon in that time does not
// wait with it.
func TestTheStartHasAnEnd(t *testing.T) {
	for what, c := range map[string]struct {
		ready, stop time.Duration // 0 for never
		want        bool
		took        time.Duration
	}{
		"the icon comes":       {3 * time.Second, 0, true, 3 * time.Second},
		"it never comes":       {0, 0, false, readyWait},
		"the person stops it":  {0, 2 * time.Second, false, 2 * time.Second},
		"it comes too late":    {readyWait + time.Second, 0, false, readyWait},
		"it comes before that": {time.Second, 2 * time.Second, true, time.Second},
	} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ready := make(chan bool)
			if c.ready > 0 {
				time.AfterFunc(c.ready, func() { close(ready) })
			}
			if c.stop > 0 {
				time.AfterFunc(c.stop, cancel)
			}
			from := time.Now()
			if got := inTime(ctx, ready); got != c.want || time.Since(from) != c.took {
				t.Errorf("%s: %v after %v", what, got, time.Since(from))
			}
		})
	}
}
