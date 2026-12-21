package web

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

// The browser's address: the connection's own, unless it comes from a
// trusted proxy; then the forwarded one, read from the right, never past a
// hop that is not a trusted proxy.
func TestClientAddress(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	for _, c := range []struct {
		name, remote string
		forwarded    []string
		real, want   string
	}{
		{name: "no proxy", remote: "192.0.2.5:4000", want: "192.0.2.5"},
		{name: "a stranger's headers are ignored", remote: "192.0.2.5:4000", forwarded: []string{"198.51.100.1"}, real: "198.51.100.2", want: "192.0.2.5"},
		{name: "IPv4 written as IPv6", remote: "[::ffff:192.0.2.5]:4000", want: "192.0.2.5"},
		{name: "a trusted proxy", remote: "10.0.0.2:80", forwarded: []string{"198.51.100.1"}, want: "198.51.100.1"},
		{name: "the browser's own made-up hop is skipped", remote: "10.0.0.2:80", forwarded: []string{"203.0.113.9, 198.51.100.1"}, want: "198.51.100.1"},
		{name: "two trusted proxies", remote: "10.0.0.2:80", forwarded: []string{"203.0.113.9, 198.51.100.1, 10.0.0.7"}, want: "198.51.100.1"},
		{name: "two headers read as one list", remote: "10.0.0.2:80", forwarded: []string{"203.0.113.9", "198.51.100.1"}, want: "198.51.100.1"},
		{name: "every hop a trusted proxy", remote: "10.0.0.2:80", forwarded: []string{"10.0.0.9, 10.0.0.8"}, want: "10.0.0.9"},
		{name: "garbage stops the reading", remote: "10.0.0.2:80", forwarded: []string{"198.51.100.1, not-an-address"}, want: "10.0.0.2"},
		{name: "a zone stops the reading", remote: "10.0.0.2:80", forwarded: []string{"fe80::1%eth0"}, want: "10.0.0.2"},
		{name: "X-Real-IP from a trusted proxy", remote: "[::1]:80", real: "198.51.100.3", want: "198.51.100.3"},
		{name: "X-Forwarded-For wins over X-Real-IP", remote: "[::1]:80", forwarded: []string{"198.51.100.1"}, real: "198.51.100.3", want: "198.51.100.1"},
		{name: "a bad X-Real-IP", remote: "[::1]:80", real: "nonsense", want: "::1"},
		{name: "a trusted proxy with no headers", remote: "10.0.0.2:80", want: "10.0.0.2"},
	} {
		r := httptest.NewRequest("GET", "/web/login", nil)
		r.RemoteAddr = c.remote
		for _, f := range c.forwarded {
			r.Header.Add("X-Forwarded-For", f)
		}
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		if got := clientAddress(r, trusted); got.String() != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// With trusted_proxies empty, the default, headers never count.
	r := httptest.NewRequest("GET", "/web/login", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", "198.51.100.1")
	r.Header.Set("X-Real-IP", "198.51.100.2")
	if got := clientAddress(r, nil); got.String() != "127.0.0.1" {
		t.Errorf("no trusted proxies: %s", got)
	}
}
