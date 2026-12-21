package test

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

var secureAddress = regexp.MustCompile(`https://127\.0\.0\.1:\d+`)

// The network address, tried through this computer's own loopback address: the
// same encrypted listener, without opening anything to other computers.
func TestTheEncryptedNetworkAddress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix signals")
	}
	fipni := build(t)
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	config := `{"listen":"127.0.0.1:0","network_listen":"127.0.0.1:0"}`
	writeConfig(t, data, config)
	server := start(t, fipni, data)
	// The address with https is printed before any line the test waits for.
	if err := server.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	printed := <-server.output
	server.cmd.Wait()
	if secureAddress.FindString(printed) == "" {
		t.Fatalf("no network address printed:\n%s", printed)
	}

	// Start again, keeping the output flowing, to use that address.
	cmd := exec.Command(fipni, "serve", "--data", data)
	cmd.Env = append(os.Environ(), "FIPNI_LANG=en")
	out := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	var url string
	for deadline := time.Now().Add(20 * time.Second); url == ""; time.Sleep(20 * time.Millisecond) {
		url = secureAddress.FindString(out.String())
		if time.Now().After(deadline) {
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
	trusting := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	status := func(client *http.Client, url, key string) (int, error) {
		r, err := http.NewRequest("GET", url+"/api/v1/pages", nil)
		if err != nil {
			t.Fatal(err)
		}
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

	if got, err := status(trusting, url, ""); err != nil || got != 401 {
		t.Errorf("without a key: %d %v", got, err)
	}
	if _, err := status(&http.Client{Timeout: 10 * time.Second}, url, ""); err == nil {
		t.Error("a client that does not trust Fipni's CA connected")
	}
	if got, err := status(trusting, "http://"+strings.TrimPrefix(url, "https://"), ""); err == nil && got < 400 {
		t.Errorf("plain http was served on the network address: %d", got)
	}
	// MinVersion is lowered on purpose: otherwise this client would refuse old
	// encryption by itself, and the test would prove nothing about Fipni.
	old := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}}}
	if _, err := status(old, url, ""); err == nil {
		t.Error("an outdated kind of encryption was accepted")
	}

	// Join over the network, as another computer would.
	keyFile := filepath.Join(t.TempDir(), "bot.key")
	code := invite(t, fipni, data, "remote-bot") // works while the server runs
	if got, err := join(fipni, url, code, keyFile); err == nil {
		t.Errorf("joined without trusting the CA: %s", got)
	}
	said, err := join(fipni, url, code, keyFile, "--ca", caFile)
	if err != nil {
		t.Fatalf("join: %v %s", err, said)
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	value := strings.TrimSpace(string(key))
	if strings.Contains(said, value) || strings.Contains(out.String(), value) || strings.Contains(out.String(), code) {
		t.Error("a key or code was printed by join or the server")
	}
	if info, _ := os.Stat(keyFile); info.Mode().Perm() != 0o600 {
		t.Errorf("key file permissions: %v", info.Mode().Perm())
	}
	if got, err := status(trusting, url, value); err != nil || got != 200 {
		t.Errorf("with a key: %d %v", got, err)
	}

	listed, err := command(fipni, "agents", "--data", data)
	if err != nil || !strings.Contains(listed, "remote-bot") || strings.Contains(listed, value) {
		t.Errorf("agents: %v %s", err, listed)
	}
	if said, err := command(fipni, "revoke", "--data", data, "remote-bot"); err != nil {
		t.Fatalf("revoke: %v %s", err, said)
	}
	if got, err := status(trusting, url, value); err != nil || got != 401 {
		t.Errorf("after revoking: %d %v", got, err)
	}
	log, err := command(fipni, "log", "--data", data)
	for _, line := range []string{"remote-bot   join", "person       invite", "person       revoke"} {
		if !strings.Contains(log, line) {
			t.Errorf("log lacks %q: %v\n%s", line, err, log)
		}
	}
	if strings.Contains(log, value) || strings.Contains(log, code) {
		t.Error("the log holds a key or code")
	}
}

func TestJoinProtectsCodesAndFiles(t *testing.T) {
	fipni := build(t)
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing")
	if err := os.WriteFile(existing, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := "fipni_invite_" + strings.Repeat("0", 40)
	for name, tc := range map[string]struct{ url, file, want string }{
		"plain http to another computer": {"http://192.0.2.1:1", filepath.Join(dir, "a"), "https://"},
		"plain http to a name":           {"http://localhost:1", filepath.Join(dir, "b"), "https://"},
		"a path in the address":          {"https://192.0.2.1:1/x", filepath.Join(dir, "c"), "give an address"},
		"an existing key file":           {"http://127.0.0.1:1", existing, "exists"},
		"nobody there":                   {"http://127.0.0.1:1", filepath.Join(dir, "d"), "could not do that"},
	} {
		out, err := join(fipni, tc.url, fake, tc.file)
		if err == nil || !strings.Contains(out, tc.want) {
			t.Errorf("%s: %v %s", name, err, out)
		}
	}
	if data, _ := os.ReadFile(existing); string(data) != "precious" {
		t.Error("an existing file was changed")
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("failed joins left files behind: %v", left)
	}
}

// With a real Fipni and a real code: --save onto a file, a folder and a missing
// folder are each refused, and then the same code joins. M15 step 4.
func TestJoinRefusalsOfSaveKeepTheCode(t *testing.T) {
	fipni, dir := build(t), dataDir(t)
	server := start(t, fipni, dir)
	code := invite(t, fipni, dir, "helper")
	keys := t.TempDir()
	existing := filepath.Join(keys, "old.key")
	if err := os.WriteFile(existing, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	for save, want := range map[string]string{
		existing:                                 "already exists",
		keys:                                     "is a folder",
		filepath.Join(keys, "nofolder", "k.key"): "there is no folder",
	} {
		out, err := join(fipni, server.url, code, save)
		if err == nil || !strings.Contains(out, want) || !strings.Contains(out, "has not been used") ||
			strings.Contains(out, "Paste the invite code") {
			t.Errorf("%s: %v %s", save, err, out)
		}
	}
	fresh := filepath.Join(keys, "new.key")
	if out, err := join(fipni, server.url, code, fresh); err != nil || !strings.Contains(out, "Joined as helper") {
		t.Fatalf("the code did not join after the refusals: %v %s", err, out)
	}
	if data, _ := os.ReadFile(existing); string(data) != "precious" {
		t.Error("the old key file was changed")
	}
}
