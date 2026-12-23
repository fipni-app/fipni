package test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// typed runs a command with a home folder of its own and something typed in, as on the
// agent's computer.
func typed(home, input, fipni string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fipni, args...)
	cmd.Env = append(os.Environ(), "FIPNI_LANG=en", "HOME="+home, "USERPROFILE="+home)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = fmt.Errorf("the command did not finish: %w", ctx.Err())
	}
	return string(out), err
}

// freeAddress is one of this computer's that nobody uses now.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

// From "fipni invite" to an agent's first page, with nothing but what is printed: the
// commands are typed as they stand, at the plain and at the encrypted address, and the key
// file and the certificate that "fipni connect" leaves are all that the agent's program gets.
func TestConnectWithWhatInvitePrints(t *testing.T) {
	fipni, dir := build(t), dataDir(t)
	secure := freeAddress(t)
	plain := freeAddress(t)
	for plain == secure {
		plain = freeAddress(t)
	}
	writeConfig(t, dir, `{"listen":"`+plain+`","network_listen":"`+secure+`"}`)
	server := start(t, fipni, dir)
	command1 := regexp.MustCompile(`(?m)^    .*(connect --url (https?)://\S+ .*)$`)
	for i, scheme := range []string{"http", "https"} {
		agent, home := []string{"near", "far"}[i], t.TempDir()
		printed, err := command(fipni, "invite", "--data", dir, agent)
		if err != nil {
			t.Fatalf("invite: %v %s", err, printed)
		}
		code := regexp.MustCompile(`fipni_invite_\S+`).FindString(printed)
		lines := command1.FindAllStringSubmatch(printed, -1)
		if len(lines) != 2 || lines[i][2] != scheme {
			t.Fatalf("the invite prints:\n%s", strings.ReplaceAll(printed, code, "CODE"))
		}
		args := strings.Fields(lines[i][1])
		said, err := typed(home, code+"\n", fipni, append(args, "--for", "claude")...)
		if err != nil || !strings.Contains(said, "Joined as "+agent) || !strings.Contains(said, "for MCP and for REST") {
			t.Fatalf("%s: %v %s", scheme, err, said)
		}
		data, err := os.ReadFile(filepath.Join(home, agent+".key"))
		if err != nil {
			t.Fatal(err)
		}
		key := strings.TrimSpace(string(data))
		if strings.Contains(said, key) || strings.Contains(said, code) {
			t.Error("the key or the code was printed")
		}

		client := &http.Client{Timeout: 20 * time.Second}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		if scheme == "https" {
			certificate, err := os.ReadFile(filepath.Join(home, "fipni-cert.pem"))
			if err != nil {
				t.Fatal(err)
			}
			pool := x509.NewCertPool()
			pool.AppendCertsFromPEM(certificate)
			transport.TLSClientConfig = &tls.Config{RootCAs: pool}
		}
		client.Transport = withKey{key, transport}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		session, err := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil).Connect(ctx,
			&sdk.StreamableClientTransport{Endpoint: args[2] + "/mcp", HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
		if err != nil {
			t.Fatalf("%s: MCP: %v", scheme, err)
		}
		defer session.Close()
		result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "create_page",
			Arguments: map[string]any{"path": "first/" + agent, "title": "T", "content": "Written by " + agent + "."}})
		if err != nil || result.IsError {
			t.Fatalf("%s: making a page: %v %+v", scheme, err, result)
		}
		if status, page, err := server.request("GET", "/api/v1/pages/first/"+agent, nil); err != nil || status != 200 || page["owner"] != agent {
			t.Errorf("%s: the page: %d %v %v", scheme, status, err, page)
		}

		// The same command again: no code, and the same key. Once the key has ended, it says so.
		if said, err := typed(home, "", fipni, args...); err != nil || !strings.Contains(said, "already holds the key of "+agent) {
			t.Errorf("%s, again: %v %s", scheme, err, said)
		}
		if said, err := command(fipni, "revoke", "--data", dir, agent); err != nil {
			t.Fatalf("revoke: %v %s", err, said)
		}
		if said, err := typed(home, "", fipni, args...); err == nil || !strings.Contains(said, "does not take the key in") || strings.Contains(said, key) {
			t.Errorf("%s, with an ended key: %v %s", scheme, err, said)
		}
	}

	// Another fingerprint: the code is not spent, and nothing is written.
	printed, err := command(fipni, "invite", "--data", dir, "third")
	if err != nil {
		t.Fatalf("invite: %v %s", err, printed)
	}
	code, home := regexp.MustCompile(`fipni_invite_\S+`).FindString(printed), t.TempDir()
	args := []string{"connect", "--url", "https://" + secure, "--save", "~/third.key", "--fingerprint"}
	if said, err := typed(home, code+"\n", fipni, append(args, strings.Repeat("0", 64))...); err == nil || !strings.Contains(said, "is not the one that --fingerprint names") {
		t.Errorf("another fingerprint: %v %s", err, said)
	}
	if files, _ := os.ReadDir(home); len(files) != 0 {
		t.Errorf("files were made: %v", files)
	}
	shown, err := command(fipni, "cert", "--data", dir)
	print := regexp.MustCompile(`\b[0-9a-f]{64}\b`).FindString(shown)
	if err != nil || print == "" {
		t.Fatalf("cert: %v %s", err, shown)
	}
	if said, err := typed(home, code+"\n", fipni, append(args, print)...); err != nil {
		t.Errorf("the same code with the right fingerprint: %v %s", err, said)
	}
}

// Behind a reverse proxy that is not in trusted_proxies, Fipni refuses MCP. The programs
// that agents run hide the reason; "fipni connect" shows it, and prints no text to paste.
func TestConnectShowsWhyMCPIsRefused(t *testing.T) {
	fipni, dir := build(t), dataDir(t)
	server := start(t, fipni, dir)
	target, err := url.Parse(server.url)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = "wiki.example.com"
		r.SetXForwarded()
	}})
	defer proxy.Close()
	printed, err := command(fipni, "invite", "--data", dir, "bot")
	if err != nil {
		t.Fatalf("invite: %v %s", err, printed)
	}
	home := t.TempDir()
	args := []string{"connect", "--url", proxy.URL, "--save", "~/bot.key", "--for", "claude"}
	said, err := typed(home, regexp.MustCompile(`fipni_invite_\S+`).FindString(printed)+"\n", fipni, args...)
	if err == nil || !strings.Contains(said, "MCP is refused there (status 403)") || !strings.Contains(said, "trusted_proxies") || strings.Contains(said, "claude mcp") {
		t.Errorf("through the proxy: %v %s", err, said)
	}
	// The key was saved, so the straight way needs no other code.
	args[slices.Index(args, proxy.URL)] = server.url
	if said, err := typed(home, "", fipni, args...); err != nil || !strings.Contains(said, "claude mcp") {
		t.Errorf("straight: %v %s", err, said)
	}
}
