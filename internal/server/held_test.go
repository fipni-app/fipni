//go:build unix

package server

import (
	"context"
	"errors"
	"net"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

// taken is an address of host where another program listens, until it is closed. A Mac
// gives the same answer when it only holds the address.
func taken(t *testing.T, host string) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// likeAMac has this computer hold addresses as a Mac does, or not.
func likeAMac(t *testing.T, mac bool) {
	was := HoldsAddresses
	HoldsAddresses = mac
	t.Cleanup(func() { HoldsAddresses = was })
}

func TestListenWaitsOnAMac(t *testing.T) {
	likeAMac(t, true)
	for _, host := range []string{"127.0.0.1", "0.0.0.0"} {
		other := taken(t, host)
		address := other.Addr().String()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		var said []string
		l, err := ListenWhenFree(ctx, address, nil, func(at string) {
			said = append(said, at)
			time.AfterFunc(700*time.Millisecond, func() { other.Close() })
		})
		if err != nil || !slices.Equal(said, []string{address}) {
			t.Fatalf("%s: %v, waited for %q", address, err, said)
		}
		defer l.Close()
		if _, looks := l.(*privateOnly); l.Addr().String() != address || looks != (host == "0.0.0.0") {
			t.Errorf("%s: opened %s as a %T", address, l.Addr(), l)
		}
	}
}

// Any other system does not hold addresses: there, one that is in use is somebody's,
// and waiting would only keep that from being said. Nor does a Mac wait when something
// else is wrong: 192.0.2.1 is for examples, and no computer has it.
func TestListenDoesNotWait(t *testing.T) {
	if HoldsAddresses != (runtime.GOOS == "darwin") {
		t.Errorf("on %s: %v", runtime.GOOS, HoldsAddresses)
	}
	for _, c := range []struct {
		mac     bool
		address string
		want    error
	}{
		{false, taken(t, "127.0.0.1").Addr().String(), syscall.EADDRINUSE},
		{true, "192.0.2.1:8766", syscall.EADDRNOTAVAIL},
	} {
		likeAMac(t, c.mac)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		waited := func(string) { t.Errorf("%s: it waits", c.address); cancel() }
		if l, err := ListenWhenFree(ctx, c.address, nil, waited); !errors.Is(err, c.want) || l != nil {
			t.Errorf("%s: %v, %v, want %v", c.address, l, err, c.want)
		}
	}
}

// Where another program has the address and keeps it, the waiting ends: by itself, later
// than a Mac lets go of one and sooner than the minute that "fipni service install"
// waits for Fipni, or with Ctrl+C. What was wrong is said each time.
func TestListenStopsWaiting(t *testing.T) {
	if heldFor <= 30*time.Second || heldFor > 50*time.Second {
		t.Errorf("waits for %v", heldFor)
	}
	likeAMac(t, true)
	for _, c := range []struct {
		what  string
		after time.Duration
		asks  bool
	}{{"by itself", 50 * time.Millisecond, false}, {"with Ctrl+C", time.Minute, true}} {
		other := taken(t, "127.0.0.1")
		late := time.AfterFunc(10*time.Second, func() { other.Close() }) // or this would hang
		defer late.Stop()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		was := heldFor
		heldFor = c.after
		l, err := ListenWhenFree(ctx, other.Addr().String(), nil, func(string) {
			if c.asks {
				cancel()
			}
		})
		heldFor = was
		if !errors.Is(err, syscall.EADDRINUSE) || l != nil {
			t.Errorf("%s: %v, %v", c.what, l, err)
		}
	}
}
