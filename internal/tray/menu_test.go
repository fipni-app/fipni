//go:build linux || windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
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

func TestOpenFlagParsingAndAlreadyRunning(t *testing.T) {
	for _, c := range []struct {
		args []string
		open bool
		ok   bool
	}{
		{nil, false, true},
		{[]string{"--open"}, true, true},
		{[]string{"--unknown"}, false, false},
		{[]string{"--open", "--extra"}, false, false},
	} {
		open, ok := parseArgs(c.args)
		if open != c.open || ok != c.ok {
			t.Errorf("parseArgs(%q) = (%v, %v), want (%v, %v)", c.args, open, ok, c.open, c.ok)
		}
	}

	var out strings.Builder
	if code := Main(t.Context(), []string{"--unknown"}, func(string) string { return "en" }, &out); code != 2 || !strings.Contains(out.String(), "--open") {
		t.Errorf("Main(--unknown): code %d, %q", code, out.String())
	}

	// Already running + --open: opens Fipni's web page directly without showing the "already there" message.
	d := &desk{there: []program{own}, says: saying(true, isRunning)}
	out.Reset()
	if code := openWhenAlready(t.Context(), d, none, true, i18n.New("en"), &out); code != 0 || out.Len() != 0 || fmt.Sprint(d.did) != "[open http://127.0.0.1:9999/web/]" {
		t.Errorf("openWhenAlready(--open, running): code %d, out %q, did %q", code, out.String(), d.did)
	}

	// Already running + --open when browser fails to open: reports the address and returns 1.
	d = &desk{there: []program{own}, says: saying(true, isRunning), openErr: errors.New("no browser")}
	out.Reset()
	if code := openWhenAlready(t.Context(), d, none, true, i18n.New("en"), &out); code != 1 || !strings.Contains(out.String(), "http://127.0.0.1:9999/web/") {
		t.Errorf("openWhenAlready(--open, error): code %d, out %q", code, out.String())
	}

	// Already running + --open when Fipni is stopped: falls back to the "already there" message.
	d = &desk{there: []program{own}, says: saying(true, isStopped)}
	out.Reset()
	if code := openWhenAlready(t.Context(), d, none, true, i18n.New("en"), &out); code != 0 || !strings.Contains(out.String(), "The icon is there already.") {
		t.Errorf("openWhenAlready(--open, stopped): code %d, out %q", code, out.String())
	}

	// Already running without --open: does not open a browser and prints "already there".
	d = &desk{there: []program{own}, says: saying(true, isRunning)}
	out.Reset()
	if code := openWhenAlready(t.Context(), d, none, false, i18n.New("en"), &out); code != 0 || len(d.did) != 0 || !strings.Contains(out.String(), "The icon is there already.") {
		t.Errorf("openWhenAlready(no --open): code %d, did %q, out %q", code, d.did, out.String())
	}
}
