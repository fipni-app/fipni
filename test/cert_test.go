package test

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A client that can only use the host name and one that uses the address must
// both be able to trust the certificate. 100.64.0.1 is an example from the
// shared range; nothing listens on it, because "cert" opens no port.
func TestCertCommandCoversAddressAndName(t *testing.T) {
	fipni := build(t)
	data := t.TempDir()
	const address, name = "100.64.0.1", "my-pc.my-tailnet.example"
	settings := func(text string) {
		t.Helper()
		writeConfig(t, data, text)
	}
	settings(`{"network_listen":"` + address + `:8766","network_names":["` + name + `"]}`)
	out, err := command(fipni, "cert", "--data", data)
	if err != nil || !strings.Contains(out, address) || !strings.Contains(out, name) {
		t.Fatalf("cert: %v %s", err, out)
	}
	file := filepath.Join(data, "tls", "cert.pem")
	first, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(first)
	if block == nil {
		t.Fatal("not a certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	for _, used := range []string{address, name} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: used}); err != nil {
			t.Errorf("a client using %s: %v", used, err)
		}
	}
	for _, other := range []string{"other.my-tailnet.example", "100.64.0.2"} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: other}); err == nil {
			t.Errorf("%s should not be covered", other)
		}
	}
	// It opens only the certificate: no database, no lock.
	for _, notMade := range []string{"fipni.db", "lock", "pages"} {
		if _, err := os.Stat(filepath.Join(data, notMade)); err == nil {
			t.Errorf("cert created %s", notMade)
		}
	}

	if out, err := command(fipni, "cert", "--data", data); err != nil {
		t.Errorf("again: %v %s", err, out)
	}
	settings(`{"network_listen":"` + address + `:8766","network_names":["` + name + `","added.example"]}`)
	if out, err := command(fipni, "cert", "--data", data); err == nil || !strings.Contains(out, "added.example") {
		t.Errorf("a new name must be reported, not silently accepted: %v %s", err, out)
	}
	if again, _ := os.ReadFile(file); string(again) != string(first) {
		t.Error("the certificate was replaced")
	}
}

func TestCertCommandNeedsSettings(t *testing.T) {
	fipni := build(t)
	missing := filepath.Join(t.TempDir(), "typo")
	if out, err := command(fipni, "cert", "--data", missing); err == nil {
		t.Errorf("a missing folder: %s", out)
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("the folder was created")
	}
	local := t.TempDir()
	writeConfig(t, local, `{}`)
	if out, err := command(fipni, "cert", "--data", local); err == nil || !strings.Contains(out, "network_listen") {
		t.Errorf("no network_listen: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(local, "tls")); err == nil {
		t.Error("a certificate was made anyway")
	}
}
