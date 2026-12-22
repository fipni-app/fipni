package test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// withKey sends an agent's key with each request, through a proxy's own client.
type withKey struct {
	key  string
	next http.RoundTripper
}

func (k withKey) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+k.key)
	return k.next.RoundTrip(r)
}

// The real program behind an encrypted reverse proxy on the same computer that
// passes its own name on, as docs/reverse-proxy.md sets one up. REST and MCP
// work once the proxy is in trusted_proxies; while it is not, MCP is refused
// and says what to do.
func TestBothDoorsBehindAReverseProxy(t *testing.T) {
	fipni := build(t)
	for _, listed := range []bool{true, false} {
		dir := dataDir(t)
		if listed {
			writeConfig(t, dir, `{"listen":"127.0.0.1:0","trusted_proxies":["127.0.0.1"]}`)
		}
		server := start(t, fipni, dir)
		target, err := url.Parse(server.url)
		if err != nil {
			t.Fatal(err)
		}
		proxy := httptest.NewTLSServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
		}})
		defer proxy.Close()

		// "example.com" is a name in the test proxy's certificate; the client is
		// sent to the proxy for it instead of asking the internet.
		transport := proxy.Client().Transport.(*http.Transport).Clone()
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, proxy.Listener.Addr().String())
		}
		client := &http.Client{Transport: withKey{server.token, transport}, Timeout: 20 * time.Second}

		reply, err := client.Get("https://example.com/api/v1/pages")
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		if reply.StatusCode != 200 {
			t.Errorf("listed %v, REST: %d", listed, reply.StatusCode)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		session, err := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil).Connect(ctx,
			&sdk.StreamableClientTransport{Endpoint: "https://example.com/mcp", HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
		if !listed {
			if err == nil {
				session.Close()
				t.Error("MCP answered through a proxy that is not listed")
			}
			reply, err := client.Post("https://example.com/mcp", "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			said, _ := io.ReadAll(reply.Body)
			reply.Body.Close()
			if reply.StatusCode != 403 || !strings.Contains(string(said), "trusted_proxies") {
				t.Errorf("not listed: %d %s", reply.StatusCode, said)
			}
			continue
		}
		if err != nil {
			t.Fatalf("MCP through a listed proxy: %v", err)
		}
		defer session.Close()
		result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "create_page",
			Arguments: map[string]any{"path": "via/proxy", "title": "T", "content": "Written over MCP, through the proxy."}})
		if err != nil || result.IsError {
			t.Fatalf("making a page: %v %+v", err, result)
		}
		if status, page, err := server.request("GET", "/api/v1/pages/via/proxy", nil); err != nil || status != 200 || page["content"] != "Written over MCP, through the proxy." {
			t.Errorf("the page made through the proxy: %d %v %v", status, err, page)
		}
	}
}
