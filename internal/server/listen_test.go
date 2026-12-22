package server

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

// arrived is a connection that says where it comes from and where it arrived, as
// one from the internet cannot be made in a test.
type arrived struct {
	net.Conn
	from, at net.Addr
	closed   bool
	read     bool
}

func (a *arrived) RemoteAddr() net.Addr { return a.from }
func (a *arrived) LocalAddr() net.Addr  { return a.at }
func (a *arrived) Close() error         { a.closed = true; return nil }
func (a *arrived) Read([]byte) (int, error) {
	a.read = true
	return 0, io.EOF
}

// queue is a listener that hands out these connections and then ends.
type queue struct {
	net.Listener
	waiting []net.Conn
}

func (q *queue) Accept() (net.Conn, error) {
	if len(q.waiting) == 0 {
		return nil, net.ErrClosed
	}
	c := q.waiting[0]
	q.waiting = q.waiting[1:]
	return c, nil
}

func tcp(t *testing.T, address string) net.Addr {
	t.Helper()
	a, err := net.ResolveTCPAddr("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// 198.51.100.x, 203.0.113.x and 2001:db8:: are reserved for examples, and count
// as public addresses; the others are private ranges.
func TestAnyIPLetsInOnlyPrivateAddresses(t *testing.T) {
	const home, tailnet, public = "192.168.1.5:8766", "100.64.0.5:8766", "203.0.113.5:8766"
	for _, c := range []struct {
		what, from, at string
		in             bool
	}{
		{"the home network", "192.168.1.9:50000", home, true},
		{"another private network, through a router", "10.1.2.3:50000", home, true},
		{"a container's network", "172.17.0.1:50000", "172.17.0.2:8766", true},
		{"Tailscale", "100.127.255.254:50000", tailnet, true},
		{"this computer itself", "127.0.0.1:50000", "127.0.0.1:8766", true},
		{"this computer, at its home address", home, home, true},
		{"an address a computer gave itself", "169.254.3.4:50000", "169.254.1.5:8766", true},
		{"a container's own computer, as Podman shows it", "169.254.1.2:50000", home, true},
		{"an IPv4 address written as IPv6", "[::ffff:192.168.1.9]:50000", home, true},

		{"the internet, at the public address", "198.51.100.9:50000", public, false},
		{"the internet, passed on by the router", "198.51.100.9:50000", home, false},
		{"the internet, at 127.0.0.1", "198.51.100.9:50000", "127.0.0.1:8766", false},
		{"a private address, at the public one", "192.168.1.9:50000", public, false},
		{"this computer, at its public address", public, public, false},
		{"just outside Tailscale's range", "100.128.0.1:50000", tailnet, false},
		{"just outside 169.254", "169.253.255.255:50000", home, false},
		{"just outside a private range", "172.32.0.1:50000", home, false},
		{"public IPv6", "[2001:db8::9]:50000", "[2001:db8::5]:8766", false},
		{"no address at all", "0.0.0.0:50000", home, false},
	} {
		one := &arrived{from: tcp(t, c.from), at: tcp(t, c.at)}
		next := &arrived{from: tcp(t, "10.0.0.9:50000"), at: tcp(t, "10.0.0.5:8766")}
		l := &privateOnly{Listener: &queue{waiting: []net.Conn{one, next}}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		got, err := l.Accept()
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if in := got == net.Conn(one); in != c.in {
			t.Errorf("%s: let in is %v, want %v", c.what, in, c.in)
		}
		if one.closed == c.in {
			t.Errorf("%s: closed is %v", c.what, one.closed)
		}
		if one.read {
			t.Errorf("%s: something was read from it before it was judged", c.what)
		}
		if next.closed {
			t.Errorf("%s: the next connection was closed too", c.what)
		}
	}
}

// An address that is not one of TCP's is not known to be private.
func TestAnUnknownKindOfAddressIsRefused(t *testing.T) {
	for _, a := range []net.Addr{nil, &net.UnixAddr{Name: "/x", Net: "unix"}, &net.IPAddr{IP: net.IPv4(10, 0, 0, 1)}, &net.TCPAddr{}} {
		if private(a) {
			t.Errorf("%#v counts as private", a)
		}
	}
}

// A refusal is told in the log with both addresses, and a port that is tried all
// day does not fill it: one line an hour, with how many there were.
func TestRefusalsAreToldOnceAnHour(t *testing.T) {
	var log bytes.Buffer
	l := &privateOnly{log: slog.New(slog.NewTextHandler(&log, nil))}
	start := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	try := func(after time.Duration) {
		l.refuse(&arrived{from: tcp(t, "198.51.100.9:50000"), at: tcp(t, "203.0.113.5:8766")}, start.Add(after))
	}
	try(0)
	if got := log.String(); !strings.Contains(got, "from=198.51.100.9:50000 at=203.0.113.5:8766 refused_since_last_said=1\n") {
		t.Errorf("the first: %q", got)
	}
	for minute := 1; minute < 60; minute++ {
		try(time.Duration(minute) * time.Minute)
	}
	if n := strings.Count(log.String(), "\n"); n != 1 {
		t.Errorf("%d lines in the first hour", n)
	}
	try(time.Hour)
	if got := log.String(); strings.Count(got, "\n") != 2 || !strings.Contains(got, "refused_since_last_said=60\n") {
		t.Errorf("after an hour: %q", got)
	}
}

// The real thing, on this computer only for a moment: any IP is every IPv4
// address and no IPv6 one, and one address is that one, with nothing around it.
func TestListenNetwork(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	all, err := ListenNetwork("0.0.0.0:0", quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer all.Close()
	if _, ok := all.(*privateOnly); !ok {
		t.Fatalf("any IP is a %T: nobody looks at where connections come from", all)
	}
	_, port, _ := net.SplitHostPort(all.Addr().String())
	taken := make(chan net.Conn, 1)
	go func() {
		c, err := all.Accept()
		if err == nil {
			taken <- c
		}
		close(taken)
	}()
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case in, ok := <-taken:
		if !ok || in.LocalAddr().String() != "127.0.0.1:"+port {
			t.Errorf("let in %v", in)
		} else {
			in.Close()
		}
	case <-time.After(5 * time.Second):
		t.Error("a connection from this computer was not let in")
	}
	if c, err := net.DialTimeout("tcp", "[::1]:"+port, 5*time.Second); err == nil {
		c.Close()
		t.Error("any IP listens on IPv6 too")
	}

	one, err := ListenNetwork("127.0.0.1:0", quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	if _, ok := one.(*net.TCPListener); !ok {
		t.Errorf("one address is a %T: it must work as it always did", one)
	}
	if _, err := ListenNetwork(all.Addr().String(), quiet); err == nil || errors.Is(err, net.ErrClosed) {
		t.Errorf("a port that is taken: %v", err)
	}
}
