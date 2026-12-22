package test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The real program with any IP. For a few seconds it listens on every IPv4
// address of the computer that runs the tests, with an empty throwaway data
// folder. What comes from the internet cannot be tried here: that is in
// internal/server/listen_test.go.
func TestAnyIPWithTheRealProgram(t *testing.T) {
	const name = "fipni-any.example.test"
	fipni, data := build(t), dataDir(t)
	writeConfig(t, data, `{"listen":"127.0.0.1:0","network_listen":"0.0.0.0:0","network_names":["`+name+`"]}`)
	cmd := exec.Command(fipni, "serve", "--data", data)
	cmd.Env = append(os.Environ(), "FIPNI_LANG=en")
	out := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	place := regexp.MustCompile(`https://` + regexp.QuoteMeta(name) + `:(\d+)`)
	var port string
	for deadline := time.Now().Add(20 * time.Second); port == ""; time.Sleep(20 * time.Millisecond) {
		if found := place.FindStringSubmatch(out.String()); found != nil {
			port = found[1]
		} else if time.Now().After(deadline) {
			t.Fatalf("not started:\n%s", out.String())
		}
	}

	caFile := filepath.Join(data, "tls", "cert.pem")
	ca, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	// ask makes a request to one of this computer's addresses, under a name or
	// an address; trust says whether the certificate has to be right for it.
	ask := func(at, host, method, path, key, body string, trust bool) (int, error) {
		client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, InsecureSkipVerify: !trust},
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(at, port))
			}}}
		r, err := http.NewRequest(method, "https://"+net.JoinHostPort(host, port)+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		reply, err := client.Do(r)
		if err != nil {
			return 0, err
		}
		defer reply.Body.Close()
		io.Copy(io.Discard, reply.Body)
		return reply.StatusCode, nil
	}

	// Every private IPv4 address of this computer answers, with a certificate
	// that is right for it. A public one, if it has any, must not.
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	tried := 0
	for _, a := range addresses {
		ip := a.(*net.IPNet).IP
		if ip.To4() == nil {
			continue
		}
		tailnet := ip.To4()[0] == 100 && ip.To4()[1]&0xC0 == 64
		private := ip.IsPrivate() || ip.IsLoopback() || tailnet
		status, err := ask(ip.String(), ip.String(), "GET", "/api/v1/pages", "", "", true)
		if private && (err != nil || status != 401) {
			t.Errorf("a private address: %d %v", status, err)
		}
		if !private && err == nil {
			t.Errorf("an address that is not private got the answer %d", status)
		}
		tried++
	}
	if tried == 0 {
		t.Fatal("tried no address")
	}
	if c, err := net.DialTimeout("tcp", net.JoinHostPort("::1", port), 5*time.Second); err == nil {
		c.Close()
		t.Error("any IP listens on IPv6 too")
	}

	// An agent joins by address and uses both doors by name; MCP answers no other.
	keyFile := filepath.Join(t.TempDir(), "bot.key")
	code := invite(t, fipni, data, "any-bot")
	if said, err := join(fipni, "https://127.0.0.1:"+port, code, keyFile, "--ca", caFile); err != nil {
		t.Fatalf("join: %v %s", err, said)
	}
	saved, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.TrimSpace(string(saved))
	const hello = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	for _, c := range []struct {
		what, host, method, path, body string
		trust                          bool
		status                         int
	}{
		{"REST by name", name, "GET", "/api/v1/pages", "", true, 200},
		{"MCP by name", name, "POST", "/mcp", hello, true, 200},
		{"MCP by address", "127.0.0.1", "POST", "/mcp", hello, true, 200},
		{"MCP under a name that is not Fipni's, by a client that checks nothing", "evil.example.test", "POST", "/mcp", hello, false, 403},
	} {
		if status, err := ask("127.0.0.1", c.host, c.method, c.path, key, c.body, c.trust); err != nil || status != c.status {
			t.Errorf("%s: %d %v, want %d", c.what, status, err, c.status)
		}
	}
	if _, err := ask("127.0.0.1", "evil.example.test", "GET", "/api/v1/pages", key, "", true); err == nil {
		t.Error("the certificate is accepted under a name that is not Fipni's")
	}
}
