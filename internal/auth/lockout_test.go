package auth

import (
	"fmt"
	"strings"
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
		for i := range 4 {
			l.Fail(one, "guess"+string(rune('a'+i)))
			if l.Locked(one, "me") {
				t.Fatalf("locked after %d", i+1)
			}
			time.Sleep(time.Minute)
		}
		l.Fail(one, "guess-e")
		if !l.Locked(one, "me") || !l.Locked("192.0.2.1:2000", "anyone") {
			t.Fatal("not locked after 5, or only on one port")
		}
		if l.Locked(other, "me") {
			t.Fatal("another address is locked too")
		}
		time.Sleep(15*time.Minute - time.Second)
		if !l.Locked(one, "me") {
			t.Fatal("unlocked before 15 minutes")
		}
		time.Sleep(time.Second)
		if l.Locked(one, "me") {
			t.Fatal("still locked after 15 minutes")
		}
		// The count starts again from nothing.
		l.Fail(one, "x")
		if l.Locked(one, "me") {
			t.Fatal("locked again after one more")
		}
	})
}

// Five wrong tries for one name, from any addresses, lock that name.
func TestLockoutByName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLockout()
		for i := range 5 {
			l.Fail("192.0.2."+string(rune('1'+i))+":80", "me")
		}
		if !l.Locked("198.51.100.1:80", "me") {
			t.Fatal("the name is not locked after 5 tries from 5 addresses")
		}
		if l.Locked("198.51.100.1:80", "someone else") {
			t.Fatal("another name is locked too")
		}
		// Only the first 256 bytes of a name count, so a long one is not new
		// every time.
		long := strings.Repeat("n", 300)
		for i := range 5 {
			l.Fail("203.0.113."+string(rune('1'+i))+":80", long+string(rune('a'+i)))
		}
		if !l.Locked("198.51.100.9:80", long) {
			t.Fatal("long names are counted apart")
		}
	})
}

// Wrong tries older than the window are forgotten; a try that works clears
// the count.
func TestLockoutForgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLockout()
		const at = "192.0.2.1:1000"
		for range 4 {
			l.Fail(at, "me")
		}
		time.Sleep(15 * time.Minute)
		l.Fail(at, "me")
		if l.Locked(at, "me") {
			t.Fatal("tries older than 15 minutes still count")
		}
		for range 3 {
			l.Fail(at, "me")
		}
		l.Clear(at, "me")
		l.Fail(at, "me")
		if l.Locked(at, "me") {
			t.Fatal("a try that worked did not clear the count")
		}
	})
}

// Old entries are forgotten once there are many, so a flood of addresses
// and names does not keep growing the memory.
func TestLockoutPrunes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLockout()
		for i := range 1500 {
			l.Fail(fmt.Sprintf("10.0.%d.%d:1", i/250, i%250), fmt.Sprint("name-", i))
		}
		if len(l.entries) != 3000 {
			t.Fatalf("%d entries, want 3000: recent tries must be kept", len(l.entries))
		}
		time.Sleep(16 * time.Minute)
		for i := range 10 {
			l.Fail(fmt.Sprintf("192.0.2.%d:1", i), fmt.Sprint("later-", i))
		}
		if len(l.entries) != 20 {
			t.Errorf("%d entries kept, want the 20 recent ones", len(l.entries))
		}
	})
}
