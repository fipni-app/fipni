package web

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

// Only where the connection comes from says that a request is a listed proxy's:
// no header can, and what is not an address never counts.
func TestFromTrustedProxy(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	for remote, want := range map[string]bool{
		"10.0.0.1:80": true, "[::1]:80": true, "[::ffff:10.0.0.1]:80": true,
		"10.0.0.2:80": false, "[::2]:80": false, "10.0.0.1": false, "": false, "@": false,
	} {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.RemoteAddr = remote
		for _, name := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded"} {
			r.Header.Set(name, "10.0.0.1")
		}
		if got := FromTrustedProxy(r, trusted); got != want {
			t.Errorf("from %q: %v", remote, got)
		}
		if FromTrustedProxy(r, nil) {
			t.Errorf("from %q: trusted with an empty list", remote)
		}
	}
}
