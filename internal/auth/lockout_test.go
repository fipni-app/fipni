package auth

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func newLockout() *Lockout { return &Lockout{Max: 5, Window: 15 * time.Minute, Lock: 15 * time.Minute} }

// Five wrong tries from one address lock it for 15 minutes, for any name,
// even with the right password; another address is not locked.
func TestLockoutByAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLockout()
		const one, other = "192.0.2.1:1000", "192.0.2.2:1000"
		for i := range 5 {
			time.Sleep(time.Minute)
			if !l.Try(one, "guess"+string(rune('a'+i))) {
				t.Fatalf("locked after %d", i)
			}
		}
		if l.Try(one, "me") || l.Try("192.0.2.1:2000", "anyone") {
			t.Fatal("not locked after 5, or only on one port")
		}
		if !l.Try(other, "me") {
			t.Fatal("another address is locked too")
		}
		time.Sleep(15*time.Minute - time.Second)
		if l.Try(one, "me") {
			t.Fatal("unlocked before 15 minutes")
		}
		time.Sleep(time.Second)
		// The count starts again from nothing.
		for i := range 5 {
			if !l.Try(one, "later"+string(rune('a'+i))) {
				t.Fatalf("after 15 minutes, locked after %d", i)
			}
		}
		if l.Try(one, "me") {
			t.Fatal("not locked again after 5 more")
		}
	})
}

// Five wrong tries for one name, from any addresses, lock that name.
func TestLockoutByName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLockout()
		for i := range 5 {
			if !l.Try("192.0.2."+string(rune('1'+i))+":80", "me") {
				t.Fatalf("locked after %d", i)
			}
		}
		if l.Try("198.51.100.1:80", "me") {
			t.Fatal("the name is not locked after 5 tries from 5 addresses")
		}
		if !l.Try("198.51.100.1:80", "someone else") {
			t.Fatal("another name is locked too")
		}
		// Only the first 256 bytes of a name count, so a long one is not new
		// every time.
		long := strings.Repeat("n", 300)
		for i := range 5 {
			l.Try("203.0.113."+string(rune('1'+i))+":80", long+string(rune('a'+i)))
		}
		if l.Try("198.51.100.9:80", long) {
			t.Fatal("long names are counted apart")
		}
	})
}

// Of many tries made at the same moment, five may be made, as of tries made
// one after another. Asking and counting are one step.
func TestLockoutManyAtOnce(t *testing.T) {
	for name, try := range map[string]func(l *Lockout, i int) bool{
		"one name":    func(l *Lockout, i int) bool { return l.Try(fmt.Sprintf("192.0.2.%d:1", i), "me") },
		"one address": func(l *Lockout, i int) bool { return l.Try("192.0.2.1:1", fmt.Sprint("name-", i)) },
	} {
		l := newLockout()
		if made := atOnce(100, func(i int) bool { return try(l, i) }); made != 5 {
			t.Errorf("%s: %d of 100 tries were let through, want 5", name, made)
		}
	}
}

// atOnce calls try from n goroutines at the same moment, and says how many
// got a yes.
func atOnce(n int, try func(i int) bool) int {
	var yes atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			if try(i) {
				yes.Add(1)
			}
		})
	}
	close(start)
	wg.Wait()
	return int(yes.Load())
}

// Wrong tries older than the window are forgotten; a try that works clears
// the count, even when it was the one that locked.
func TestLockoutForgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLockout()
		const at = "192.0.2.1:1000"
		tries := func(n int, when string) {
			t.Helper()
			for i := range n {
				if !l.Try(at, "me") {
					t.Fatalf("%s: locked after %d", when, i)
				}
			}
		}
		tries(4, "at first")
		time.Sleep(15 * time.Minute)
		tries(5, "when the first are 15 minutes old")
		l.Clear(at, "me") // the fifth was right
		tries(5, "after one that worked")
		if l.Try(at, "me") {
			t.Fatal("not locked after 5")
		}
	})
}

// Old entries are forgotten once there are many, so a flood of addresses
// and names does not keep growing the memory.
func TestLockoutPrunes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLockout()
		for i := range 1500 {
			l.Try(fmt.Sprintf("10.0.%d.%d:1", i/250, i%250), fmt.Sprint("name-", i))
		}
		if len(l.entries) != 3000 {
			t.Fatalf("%d entries, want 3000: recent tries must be kept", len(l.entries))
		}
		time.Sleep(16 * time.Minute)
		for i := range 10 {
			l.Try(fmt.Sprintf("192.0.2.%d:1", i), fmt.Sprint("later-", i))
		}
		if len(l.entries) != 20 {
			t.Errorf("%d entries kept, want the 20 recent ones", len(l.entries))
		}
	})
}
