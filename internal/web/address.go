package web

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// clientAddress is the browser's address, as the login lockout counts it and
// the list of signed-in devices shows it.
//
// It is the address the connection comes from (RemoteAddr), unless that is a
// reverse proxy the person listed in trusted_proxies. Only then are
// X-Forwarded-For and X-Real-IP read: anyone else could write any address in
// them, to get round the lockout or to blame another address.
//
// X-Forwarded-For lists every hop, each proxy adding the address it got the
// request from on the right. Read from the right, the first address that is
// not a trusted proxy is the browser: what is left of it was written by the
// browser or a proxy not trusted, and could be anything. A value that is not
// an address stops the reading, and the proxy's own address is used.
func clientAddress(r *http.Request, trusted []netip.Prefix) netip.Addr {
	at, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	peer := at.Addr().Unmap()
	if !isTrusted(peer, trusted) {
		return peer
	}
	var hops []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(header, ",")...)
	}
	if len(hops) > 0 {
		last := peer
		for _, hop := range slices.Backward(hops) {
			addr, err := netip.ParseAddr(strings.TrimSpace(hop))
			if err != nil || addr.Zone() != "" {
				return peer
			}
			last = addr.Unmap()
			if !isTrusted(last, trusted) {
				return last
			}
		}
		return last // every hop is a trusted proxy: the first is as far back as it goes
	}
	if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); real != "" {
		if addr, err := netip.ParseAddr(real); err == nil && addr.Zone() == "" {
			return addr.Unmap()
		}
	}
	return peer
}

// FromTrustedProxy says whether a request comes straight from a reverse proxy the
// person listed in trusted_proxies. The connection says so (RemoteAddr), never a
// header. The front door asks it too, before it lets MCP through under a proxy's
// own name.
func FromTrustedProxy(r *http.Request, trusted []netip.Prefix) bool {
	at, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && isTrusted(at.Addr().Unmap(), trusted)
}

// overHTTPS says whether the browser's own connection is encrypted: straight to
// Fipni's network address, or to a reverse proxy the person listed in
// trusted_proxies that says so in X-Forwarded-Proto. From anyone else that
// header is ignored, as X-Forwarded-For is. If it holds several values, the last
// one counts: the proxy next to Fipni wrote it, and what is before it could
// come from the browser.
func overHTTPS(r *http.Request, trusted []netip.Prefix) bool {
	if r.TLS != nil {
		return true
	}
	if !FromTrustedProxy(r, trusted) {
		return false
	}
	values := strings.Split(strings.Join(r.Header.Values("X-Forwarded-Proto"), ","), ",")
	return strings.EqualFold(strings.TrimSpace(values[len(values)-1]), "https")
}

func isTrusted(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// limiterKey is an address in the form auth.Limiter reads: with a port, which
// it leaves out.
func limiterKey(addr netip.Addr) string {
	if !addr.IsValid() {
		return ""
	}
	return netip.AddrPortFrom(addr, 0).String()
}
