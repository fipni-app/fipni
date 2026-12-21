package auth

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Each address has a count of its own, and gets its tries back once they are
// older than the window.
func TestLimiterCountsEachAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // the clock in here only moves when the test sleeps
		l := &Limiter{Max: 3, MaxAll: 100, Window: time.Minute}
		const one, other = "192.0.2.1:1000", "192.0.2.2:1000"
		for i := range 3 {
			if !l.Allowed(one) {
				t.Fatalf("waits after %d", i)
			}
			l.Record(one, true) // a try that worked is not counted
			l.Record(one, false)
			time.Sleep(10 * time.Second)
		}
		if l.Allowed(one) || l.Allowed("192.0.2.1:2000") {
			t.Error("not held back after 3, or only on the same port")
		}
		if !l.Allowed(other) {
			t.Error("another address waits too")
		}
		// 30 seconds have gone by. The first failure is a minute old in 30 more.
		time.Sleep(30 * time.Second)
		if l.Allowed(one) {
			t.Error("let through before the minute is over")
		}
		time.Sleep(time.Second)
		if !l.Allowed(one) {
			t.Error("still held back after the minute")
		}
		l.Record(one, false)
		if l.Allowed(one) {
			t.Error("only the oldest failure is forgotten, not all of them")
		}
	})
}

// A flood from many addresses makes everyone wait, and no more failures are
// remembered than the ceiling.
func TestLimiterHasACeilingForAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &Limiter{Max: 3, MaxAll: 5, Window: time.Minute}
		for i := range 20 {
			from := fmt.Sprintf("192.0.2.%d:1000", i)
			if got := l.Allowed(from); got != (i < 5) {
				t.Errorf("address %d: allowed = %v", i, got)
			} else if got {
				l.Record(from, false)
			}
		}
		if len(l.failures) != 5 {
			t.Errorf("%d failures remembered, want 5", len(l.failures))
		}
		time.Sleep(time.Minute + time.Second)
		if !l.Allowed("192.0.2.99:1000") || len(l.failures) != 0 {
			t.Errorf("after the minute: %d failures remembered", len(l.failures))
		}
	})
}

// Try asks and counts in one step: of many tries at the same moment, no more
// than Max get through, and a refused one is not counted. Worked takes back
// one try, of that address only.
func TestLimiterTry(t *testing.T) {
	l := &Limiter{Max: 3, MaxAll: 5, Window: time.Hour}
	if made := atOnce(100, func(i int) bool { return l.Try(fmt.Sprintf("192.0.2.1:%d", 1000+i)) }); made != 3 {
		t.Errorf("%d of 100 tries from one address were let through, want 3", made)
	}
	if len(l.failures) != 3 {
		t.Errorf("%d tries counted, want 3", len(l.failures))
	}
	l.Worked("192.0.2.9:1") // an address with no try: nothing to take back
	l.Worked("192.0.2.1:9")
	if !l.Try("192.0.2.1:1") || l.Try("192.0.2.1:1") {
		t.Error("one try that worked does not give back exactly one")
	}
	if made := atOnce(100, func(i int) bool { return l.Try(fmt.Sprintf("198.51.100.%d:1", i)) }); made != 2 {
		t.Errorf("%d more were let through from other addresses, want 2: 5 in all", made)
	}
}

func TestWhatCountsAsOneAddress(t *testing.T) {
	for _, c := range []struct {
		name, a, b string
		same       bool
	}{
		{"another port", "192.0.2.1:1000", "192.0.2.1:2000", true},
		{"another IPv4 address", "192.0.2.1:1000", "192.0.2.2:1000", false},
		{"one IPv6 network", "[2001:db8:1:2::1]:1000", "[2001:db8:1:2:ffff:ffff:ffff:ffff]:1000", true},
		{"another IPv6 network", "[2001:db8:1:2::1]:1000", "[2001:db8:1:3::1]:1000", false},
		{"with the name of a network card", "[fe80::1%one]:1000", "[fe80::2%one]:1000", true},
		{"IPv4 written as IPv6", "[::ffff:192.0.2.1]:1000", "192.0.2.1:1000", true},
		{"two of them", "[::ffff:192.0.2.1]:1000", "[::ffff:192.0.2.2]:1000", false},
		{"not addresses", "", "something", true},
	} {
		if a, b := address(c.a), address(c.b); (a == b) != c.same {
			t.Errorf("%s: %q and %q, want the same: %v", c.name, a, b, c.same)
		}
	}
}

// Each kind of key or code has a shape of its own, which no other kind has,
// and two made one after the other differ.
func TestEachKindHasItsOwnShape(t *testing.T) {
	kinds := []struct {
		name  string
		make  func() string
		looks func(string) bool
		want  string // the prefix, then this many hex digits
		n     int
	}{
		{"key", NewKey, LooksLikeKey, "fipni_key_", 64},
		{"invite code", NewInviteCode, LooksLikeInviteCode, "fipni_invite_", 40},
		{"login code", NewLoginCode, LooksLikeLoginCode, "fipni_login_", 40},
		{"session", NewSession, LooksLikeSession, "fipni_session_", 64},
	}
	for _, k := range kinds {
		one, two := k.make(), k.make()
		if one == two {
			t.Errorf("%s: two alike", k.name)
		}
		if rest, ok := strings.CutPrefix(one, k.want); !ok || len(rest) != k.n || strings.Trim(rest, "0123456789abcdef") != "" {
			t.Errorf("%s: %d characters with prefix %q, want %d hex digits after it", k.name, len(one), k.want, k.n)
		}
		for _, other := range kinds {
			if got := other.looks(one); got != (other.name == k.name) {
				t.Errorf("a %s looks like a %s: %v", k.name, other.name, got)
			}
		}
		rest := strings.TrimPrefix(one, k.want)
		for what, bad := range map[string]string{
			"one digit short": one[:len(one)-1],
			"one digit more":  one + "0",
			"capitals":        k.want + strings.ToUpper(rest),
			"not hex":         k.want + "g" + rest[1:],
			"no prefix":       rest,
			"a space after":   one + " ",
			"the prefix only": k.want,
		} {
			if k.looks(bad) {
				t.Errorf("%s, %s: looks like one", k.name, what)
			}
		}
	}
}

// What is stored in place of a key is its SHA-256, in hex.
func TestFingerprintIsSHA256(t *testing.T) {
	if got := Fingerprint("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("Fingerprint(abc) = %s", got)
	}
}

// Who a request comes from travels with it; a request the door did not mark
// comes from nobody.
func TestTheAgentTravelsWithTheRequest(t *testing.T) {
	ctx := WithAgent(context.Background(), "alice")
	if got := Agent(ctx); got != "alice" {
		t.Errorf("Agent = %q", got)
	}
	// A value stored under some other key, of a type of its own, is not an agent.
	type otherKey struct{}
	if got := Agent(context.WithValue(context.Background(), otherKey{}, "alice")); got != "" {
		t.Errorf("an unmarked request comes from %q", got)
	}
}
