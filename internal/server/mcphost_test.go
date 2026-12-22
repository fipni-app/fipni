package server_test

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
)

const askMCP = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

// asked is a request to MCP, or to REST, as it arrives at Fipni.
type asked struct {
	at     string // Fipni's own address, where the request arrived
	from   string // where the connection comes from
	host   string // the name asked for
	header map[string]string
}

func (d *door) ask(method, target, body string, a asked) (status int, code, text string) {
	d.t.Helper()
	w := d.send(method, target, d.key, []byte(body), func(r *http.Request) {
		at, err := net.ResolveTCPAddr("tcp", a.at)
		if err != nil {
			d.t.Fatal(err)
		}
		*r = *r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(at)))
		r.RemoteAddr, r.Host = a.from, a.host
		r.Header.Set("Accept", "application/json, text/event-stream")
		for name, value := range a.header {
			r.Header.Set(name, value)
		}
	})
	return w.Code, errorCode(w), w.Body.String()
}

const (
	here  = "127.0.0.1:8765"
	name  = "wiki.example.test"
	proxy = "127.0.0.1:50000"
)

// A reverse proxy on this computer passes its own name on. MCP answers under it
// only when the connection comes straight from an address in trusted_proxies.
func TestMCPUnderAProxysName(t *testing.T) {
	none := newDoor(t)
	listed := newDoorWith(t, func(c *config.Config) { c.TrustedProxies = []string{"127.0.0.1", "::1"} })
	other := newDoorWith(t, func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.1"} })
	claims := map[string]string{"X-Forwarded-For": "10.0.0.1", "X-Real-IP": "10.0.0.1", "X-Forwarded-Proto": "https",
		"X-Forwarded-Host": "localhost", "Forwarded": "for=10.0.0.1;host=localhost;proto=https"}
	for _, c := range []struct {
		what   string
		door   *door
		asked  asked
		status int
	}{
		{"a listed proxy", listed, asked{here, proxy, name, nil}, 200},
		{"a listed proxy, name with a port", listed, asked{here, proxy, name + ":8443", nil}, 200},
		{"a listed proxy, over IPv6", listed, asked{"[::1]:8765", "[::1]:50000", name, nil}, 200},
		{"a listed proxy, an IPv4 address written as IPv6", listed, asked{here, "[::ffff:127.0.0.1]:50000", name, nil}, 200},
		{"a listed proxy, with the usual headers", listed, asked{here, proxy, name, claims}, 200},

		{"no proxy listed", none, asked{here, proxy, name, nil}, 403},
		{"no proxy listed, over IPv6", none, asked{"[::1]:8765", "[::1]:50000", name, nil}, 403},
		{"no proxy listed, headers that claim one", none, asked{here, proxy, name, claims}, 403},
		{"another proxy listed", other, asked{here, proxy, name, nil}, 403},
		{"another proxy listed, headers that claim to be it", other, asked{here, proxy, name, claims}, 403},
		{"a neighbour of the listed address", listed, asked{here, "127.0.0.2:50000", name, nil}, 403},
		{"a name that only begins like this computer's", none, asked{here, proxy, "localhost.example.test", nil}, 403},
		{"an address that is not this computer's", none, asked{here, proxy, "192.0.2.7:8765", nil}, 403},
		{"no name at all", none, asked{here, proxy, "", nil}, 403},

		// What never needed a proxy goes on as before.
		{"by address", none, asked{here, proxy, here, nil}, 200},
		{"by address, no port", none, asked{here, proxy, "127.0.0.1", nil}, 200},
		{"by IPv6 address", none, asked{"[::1]:8765", "[::1]:50000", "[::1]:8765", nil}, 200},
		{"by IPv6 address, no port", none, asked{"[::1]:8765", "[::1]:50000", "[::1]", nil}, 200},
		{"as localhost", none, asked{here, proxy, "LocalHost:8765", nil}, 200},
		{"at the network address, by any name", none, asked{"10.0.0.5:8766", "10.0.0.9:50000", name, nil}, 200},
	} {
		status, code, text := c.door.ask("POST", "/mcp", askMCP, c.asked)
		if status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.what, status, c.status, text)
		}
		if c.status == 403 && (code != "forbidden" || !strings.Contains(text, "trusted_proxies") || !strings.Contains(text, "docs/reverse-proxy.md")) {
			t.Errorf("%s: the refusal does not say what to do: %s", c.what, text)
		}
		if c.status == 200 && !strings.Contains(text, `"serverInfo"`) {
			t.Errorf("%s: not MCP's answer: %s", c.what, text)
		}
	}
}

// What a web page sends never reaches MCP, even with a key: at every address, under
// every name, through a listed proxy or not. Browsers send Origin with what a page
// posts, and "null" when they hide where it is from. The same request without it,
// an agent's, is answered.
func TestMCPRefusesAWebPage(t *testing.T) {
	d := newDoorWith(t, func(c *config.Config) {
		c.TrustedProxies = []string{"127.0.0.1", "10.0.0.9"}
		c.NetworkListen, c.NetworkNames = "0.0.0.0:8766", []string{"nas"}
	})
	const plain, https = "/mcp", "https://fipni/mcp"
	for _, c := range []struct{ what, target, at, from, host string }{
		{"a listed proxy on this computer", plain, here, proxy, name},
		{"this computer's own address", plain, here, proxy, here},
		{"localhost", plain, here, proxy, "localhost:8765"},
		{"this computer's own address, encrypted", https, "127.0.0.1:8766", proxy, "nas:8766"},
		{"the network address", https, "10.0.0.5:8766", "10.0.0.7:50000", "10.0.0.5:8766"},
		{"the network address, under a name that is not Fipni's", https, "10.0.0.5:8766", "10.0.0.7:50000", name},
		{"the network address, through a listed proxy", https, "10.0.0.5:8766", "10.0.0.9:50000", name},
	} {
		a := asked{c.at, c.from, c.host, nil}
		if status, _, text := d.ask("POST", c.target, askMCP, a); status != 200 {
			t.Errorf("%s, an agent: %d %s", c.what, status, text)
		}
		for _, origin := range []string{"https://" + c.host, "http://" + c.host, "https://evil.example", "null", ""} {
			a.header = map[string]string{"Origin": origin}
			for _, method := range []string{"POST", "GET", "DELETE"} {
				status, code, text := d.ask(method, c.target, askMCP, a)
				if status != 403 || code != "forbidden" || !strings.Contains(text, "a web page asked for MCP") {
					t.Errorf("%s, %s with Origin %q: %d %s", c.what, method, origin, status, text)
				}
			}
		}
	}
}

// A proxy opens no door by itself: the agent's key is asked for first, and the
// refusal of a name is not told to someone without one.
func TestAProxyStillNeedsAKey(t *testing.T) {
	for _, list := range [][]string{nil, {"127.0.0.1"}} {
		d := newDoorWith(t, func(c *config.Config) { c.TrustedProxies = list })
		d.key = ""
		if status, code, text := d.ask("POST", "/mcp", askMCP, asked{here, proxy, name, nil}); status != 401 || code != "unauthorized" {
			t.Errorf("trusted_proxies %v, no key: %d %s", list, status, text)
		}
	}
}

// REST has never looked at the name, and still does not: a proxy that worked
// before this check goes on working.
func TestRESTAnswersUnderAnyName(t *testing.T) {
	d := newDoor(t)
	if status, _, text := d.ask("GET", "/api/v1/pages", "", asked{here, proxy, name, nil}); status != 200 {
		t.Errorf("REST under a proxy's name: %d %s", status, text)
	}
}

// With any IP, Fipni listens at 127.0.0.1 with encryption too, and some systems
// lead a computer's own name there. MCP answers under the names in network_names,
// over HTTPS only; every other name is refused as before.
func TestMCPUnderFipnisOwnNames(t *testing.T) {
	d := newDoorWith(t, func(c *config.Config) {
		c.NetworkListen, c.NetworkNames = "0.0.0.0:8766", []string{"nas", "nas.home.example", "192.168.1.20", "fd00::5"}
	})
	const plain, https = "/mcp", "https://fipni/mcp"
	for _, c := range []struct {
		what, target, host string
		status             int
	}{
		{"a listed name", https, "nas:8766", 200},
		{"a listed name, no port", https, "nas.home.example", 200},
		{"a listed name in capitals", https, "NAS:8766", 200},
		{"this computer's own address", https, "127.0.0.1:8766", 200},

		{"a listed address, as a container's own computer is reached", https, "192.168.1.20:8766", 200},

		{"a listed IPv6 address", https, "[fd00::5]:8766", 200},
		{"a listed IPv6 address, no port", https, "[fd00::5]", 200},

		{"an IPv6 address not listed, no port", https, "[fd00::6]", 403},
		{"a listed address without encryption", plain, "192.168.1.20:8766", 403},
		{"an address not listed", https, "192.168.1.21:8766", 403},
		{"a listed name without encryption", plain, "nas:8766", 403},
		{"a name not listed", https, name, 403},
		{"a name that only begins like a listed one", https, "nas.example.test:8766", 403},
		{"a name that only ends like a listed one", https, "x.nas:8766", 403},
		{"no name at all", https, "", 403},
	} {
		if status, _, text := d.ask("POST", c.target, askMCP, asked{"127.0.0.1:8766", proxy, c.host, nil}); status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.what, status, c.status, text)
		}
	}
}
