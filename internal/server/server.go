// Package server puts REST and MCP behind one front door, so that both get the
// same checks on who is calling and on what is sent.
package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/api"
	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/mcp"
	"github.com/fipni-app/fipni/internal/settings"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/web"
)

// MaxBodyBytes leaves room for the largest page after JSON escaping, which can
// make text up to six times longer.
const MaxBodyBytes = 6*core.MaxContentBytes + 64<<10

// Joining needs no key, so what it accepts is limited tightly.
const (
	maxJoinBytes       = 4 << 10
	maxJoinFailures    = 10  // in each joinWindow, from one address
	maxAllJoinFailures = 100 // the same, from all addresses together
	joinWindow         = time.Minute
)

// New returns the handler for everything Fipni serves, on this computer and on
// the network alike. Every request needs an agent's key, including to
// addresses that do not exist. The exceptions are joining, and the person's
// web page under /web/, which needs a browser session instead.
//
// manager is what the web page's Settings works with. It is only handed on to
// the web page; nil leaves Settings out.
func New(service *core.Service, text i18n.Printer, log *slog.Logger, version string, manager *settings.Manager) http.Handler {
	joins := &auth.Limiter{Max: maxJoinFailures, MaxAll: maxAllJoinFailures, Window: joinWindow}
	join := api.NewJoin(service, text, log, joins.Worked)
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHost(service, text, mcp.New(service, text, log, version, MaxBodyBytes)))
	mux.Handle("/", api.New(service, text, log))
	pages := web.New(service, text, log, manager)

	// body reads the request and checks its size and text encoding. It also
	// gives its length in characters, for the token meter.
	body := func(w http.ResponseWriter, r *http.Request, limit int64) (chars int64, ok bool) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		switch {
		case errors.As(err, new(*http.MaxBytesError)):
			api.WriteError(w, text, http.StatusRequestEntityTooLarge, "too_large", "")
		case err != nil:
			api.WriteError(w, text, http.StatusBadRequest, "invalid", "the request could not be read")
		case !utf8.Valid(data):
			// Go's JSON reader would quietly replace bad bytes, changing the text.
			api.WriteError(w, text, http.StatusBadRequest, "invalid", "the request is not valid UTF-8 text")
		default:
			r.Body = io.NopCloser(bytes.NewReader(data))
			r.ContentLength = int64(len(data))
			return int64(utf8.RuneCount(data)), true
		}
		return 0, false
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if r.Method == http.MethodPost && r.URL.Path == api.JoinPath {
			// A browser adds Origin to requests a web page makes. Agents do not.
			if r.Header.Get("Origin") != "" {
				api.WriteError(w, text, http.StatusForbidden, "forbidden", "joining from a web page is not allowed")
				return
			}
			// Counted before it is read, and taken back once it has worked: of
			// many tries at the same moment, each sees the others.
			if !joins.Try(r.RemoteAddr) {
				w.Header().Set("Retry-After", "60")
				api.WriteError(w, text, http.StatusTooManyRequests, "slow_down", "")
				return
			}
			if _, ok := body(w, r, maxJoinBytes); ok {
				join.ServeHTTP(w, r)
			}
			return
		}

		// The person's web page has its own door: a browser session, from a
		// one-time link or the name and password, never an agent's key.
		// A browser that opens the bare address ("http://127.0.0.1:8765") without
		// a key is sent there too, instead of seeing a JSON error meant for agents.
		if r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			r.Header.Get("Authorization") == "" && strings.Contains(r.Header.Get("Accept"), "text/html") {
			http.Redirect(w, r, web.Prefix, http.StatusFound)
			return
		}
		if r.URL.Path == "/web" {
			http.Redirect(w, r, web.Prefix, http.StatusMovedPermanently)
			return
		}
		if strings.HasPrefix(r.URL.Path, web.Prefix) {
			pages.ServeHTTP(w, r)
			return
		}

		// The key is checked before anything is read from the request.
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		var who string
		var err error = store.ErrNoSuchAgent
		if ok {
			who, err = service.Authenticate(key)
		}
		if errors.Is(err, store.ErrNoSuchAgent) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			api.WriteError(w, text, http.StatusUnauthorized, "unauthorized", "")
			return
		}
		var stopped *core.Stopped
		if errors.As(err, &stopped) {
			api.WriteError(w, text, http.StatusServiceUnavailable, core.ErrorCode(err), err.Error())
			return
		}
		if err != nil {
			log.Error("could not check a key", "error", err)
			api.WriteError(w, text, http.StatusInternalServerError, core.CodeInternal, "")
			return
		}
		charsIn, ok := body(w, r, MaxBodyBytes)
		if !ok {
			return
		}
		out := &counter{ResponseWriter: w}
		mux.ServeHTTP(out, r.WithContext(auth.WithAgent(r.Context(), who)))
		// The token meter: one place for both doors. A failure to count is
		// logged; the agent already has its answer.
		if err := service.CountTraffic(who, charsIn, out.chars); err != nil {
			log.Error("could not add to the token meter", "agent", who, "error", err)
		}
	})
}

// mcpHost refuses two kinds of MCP request.
//
// First, whatever a web page sends, at every address and under every name.
// Browsers add Origin to it, whatever the page wants, and agents do not. Fipni
// has no page that uses MCP, so there is no Origin to let in, not even its own.
//
// Second, a request that arrives at this computer's own address (127.0.0.1 or
// ::1) but asks for another host name. A bad web page can point a name of its own
// at this computer and so reach programs that only listen here ("DNS rebinding");
// the name it asks for gives it away, also where Origin is missing.
//
// A reverse proxy on this computer passes on a name of its own too. It gets
// through when the connection comes straight from an address in trusted_proxies.
// What a request says about itself in X-Forwarded-For and the like is not looked
// at, as anyone can write that. A listed 127.0.0.1 is also every browser on this
// computer: that is what the first refusal is for.
//
// Over HTTPS, a name in network_names is Fipni's own too. With any IP Fipni also
// listens at 127.0.0.1, encrypted, and some systems (Debian) lead a computer's own
// name there. A bad web page cannot use this: its name is not in the list, and
// the browser would refuse the certificate under it.
//
// This stands in for the MCP library's own check, which knows no proxies
// (mcp.New turns it off). REST has never had one: there, as here, it is the key
// that keeps others out, and a web page does not know it.
func mcpHost(service *core.Service, text i18n.Printer, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Origin")) > 0 {
			api.WriteError(w, text, http.StatusForbidden, "forbidden",
				"a web page asked for MCP (the request has an Origin header, which browsers add): only agents may use it")
			return
		}
		at, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		if ok && thisComputer(at.String()) && !thisComputer(r.Host) && !ownName(r, service.Settings().NetworkNames) &&
			!web.FromTrustedProxy(r, service.TrustedProxies()) {
			api.WriteError(w, text, http.StatusForbidden, "forbidden", fmt.Sprintf(
				"MCP was asked for as %q, which is not a name of this computer itself. If that is your reverse proxy, put the proxy's own address in trusted_proxies: see docs/reverse-proxy.md", r.Host))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// thisComputer says whether an address or a Host header, with or without a
// port, is this computer's own: localhost, 127.0.0.1 (or another 127 address) or
// ::1.
func thisComputer(address string) bool {
	host := withoutPort(address)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// ownName says whether an encrypted request asks for one of the names in
// network_names, with or without a port.
func ownName(r *http.Request, names []string) bool {
	host := withoutPort(r.Host)
	return r.TLS != nil && slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, host) })
}

// withoutPort is the host in an address or a Host header, which may have a port
// or not. An IPv6 address loses its brackets either way.
func withoutPort(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil { // no port
		host = strings.Trim(address, "[]")
	}
	return host
}

// counter passes a response on and counts its characters: the bytes that
// start one in UTF-8, which is right even when a character is split across
// two writes. Flush and Unwrap pass through, so MCP's streamed replies still
// go out as they are written.
type counter struct {
	http.ResponseWriter
	chars int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	for _, b := range p[:n] {
		if b&0xC0 != 0x80 { // not a continuation byte
			c.chars++
		}
	}
	return n, err
}

func (c *counter) Flush() { http.NewResponseController(c.ResponseWriter).Flush() }

func (c *counter) Unwrap() http.ResponseWriter { return c.ResponseWriter }
