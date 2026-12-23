package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/fipni-app/fipni/internal/config"
)

// ListenNetwork opens network_listen, the encrypted address for other computers.
//
// One private address is simply opened. With any IP (0.0.0.0) Fipni listens on
// every IPv4 address this computer has, and one of those can be on the internet;
// or a router can pass on what comes from there. So each connection is looked
// at, and only those between two private addresses are let in.
func ListenNetwork(address string, log *slog.Logger) (net.Listener, error) {
	if !config.AnyIP(address) {
		return net.Listen("tcp", address)
	}
	// "tcp4", because "tcp" would open every IPv6 address too, whatever the
	// 0.0.0.0 says. Why IPv6 stays closed: config.AnyIP.
	l, err := net.Listen("tcp4", address)
	if err != nil {
		return nil, err
	}
	return &privateOnly{Listener: l, log: log}, nil
}

// HoldsAddresses says that this computer is a Mac, which keeps an address for the user
// whose program had it. After a program hangs up, the system remembers the connection
// for 30 seconds more. Elsewhere a new program may take the address all the same. A Mac
// allows that only to the same user and to the administrator, and tells every other
// user "address already in use" (in_pcbbind, in the source that Apple publishes).
//
// So a Fipni that a person ran and stopped keeps the one under its own user from
// starting, although nothing is there, and the administrator who looks first sees
// nothing wrong. A variable, so that tests can try it on other systems.
var HoldsAddresses = runtime.GOOS == "darwin"

// How long to go on trying an address in use, and how often. More than the 30 seconds,
// and less than the minute that "fipni service" waits for Fipni.
var (
	heldFor  = 40 * time.Second
	heldLook = 500 * time.Millisecond
)

// ListenWhenFree opens an address as ListenNetwork does. On a Mac it goes on trying one
// that is in use, for a while, and says so once, through waiting. It cannot tell an
// address that is only held from one that another program has: the system gives the same
// answer, and connecting to it to find out would be a network call.
func ListenWhenFree(ctx context.Context, address string, log *slog.Logger, waiting func(address string)) (net.Listener, error) {
	l, err := ListenNetwork(address, log)
	if !HoldsAddresses || !errors.Is(err, syscall.EADDRINUSE) {
		return l, err
	}
	waiting(address)
	ctx, cancel := context.WithTimeout(ctx, heldFor)
	defer cancel()
	for errors.Is(err, syscall.EADDRINUSE) {
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(heldLook):
		}
		l, err = ListenNetwork(address, log)
	}
	return l, err
}

// refusedEvery is how often, at most, the log speaks of refused connections. A
// port that is open to the internet is tried all day, and each try would
// otherwise be a line.
const refusedEvery = time.Hour

// privateOnly is a listener that lets in only connections from a private address
// to a private address (see private). It hangs up on any other before a byte
// is read, so whoever is on the internet does not even get the certificate.
type privateOnly struct {
	net.Listener
	log *slog.Logger

	mu      sync.Mutex
	refused int       // since the log last spoke of it
	said    time.Time // when it did
}

func (p *privateOnly) Accept() (net.Conn, error) {
	for {
		c, err := p.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if private(c.LocalAddr()) && private(c.RemoteAddr()) {
			return c, nil
		}
		p.refuse(c, time.Now())
	}
}

// private is false for whatever is not clearly a private address. One that starts
// with 169.254 counts too: a computer gives itself one when no network does, and
// no router passes it on, so it is never the internet. Podman shows a container
// its own computer under such an address.
func private(a net.Addr) bool {
	tcp, ok := a.(*net.TCPAddr)
	return ok && (config.Private(tcp.IP) || tcp.IP.IsLinkLocalUnicast())
}

func (p *privateOnly) refuse(c net.Conn, now time.Time) {
	from, at := c.RemoteAddr(), c.LocalAddr()
	if tcp, ok := c.(*net.TCPConn); ok {
		// Drop it at once: an ordinary goodbye makes this computer remember
		// each connection for a while.
		tcp.SetLinger(0)
	}
	c.Close()

	p.mu.Lock()
	defer p.mu.Unlock()
	p.refused++
	if !p.said.IsZero() && now.Sub(p.said) < refusedEvery {
		return
	}
	p.log.Warn("refused a connection: network_listen is any IP, and then only private addresses may connect",
		"from", from, "at", at, "refused_since_last_said", p.refused)
	p.refused, p.said = 0, now
}
