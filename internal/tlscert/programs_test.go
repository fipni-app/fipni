package tlscert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// answer is what a program shows when it trusted the server and got its page.
const answer = "hello from the test server"

// The programs that people and agents connect with, each asked to fetch a page
// from ADDRESS. CERT is the certificate it is given to trust; with none, it is
// left with the ones that came with the computer.
var programs = []struct {
	name   string
	with   []string // the command when it is given the certificate
	alone  []string // the command without it
	refuse string   // part of what it says when it does not trust the server
}{
	{"curl",
		[]string{"curl", "-q", "-sS", "--noproxy", "*", "--max-time", "20", "--cacert", "CERT", "https://ADDRESS/"},
		[]string{"curl", "-q", "-sS", "--noproxy", "*", "--max-time", "20", "https://ADDRESS/"},
		"certificate"},
	{"python3",
		[]string{"python3", "-I", "-c", pythonFetch, "ADDRESS", "CERT"},
		[]string{"python3", "-I", "-c", pythonFetch, "ADDRESS"},
		"CERTIFICATE_VERIFY_FAILED"},
	{"openssl",
		[]string{"openssl", "s_client", "-connect", "ADDRESS", "-verify_ip", "127.0.0.1", "-x509_strict", "-verify_return_error", "-quiet", "-CAfile", "CERT"},
		[]string{"openssl", "s_client", "-connect", "ADDRESS", "-verify_ip", "127.0.0.1", "-x509_strict", "-verify_return_error", "-quiet"},
		"certificate verify failed"},
	{"node",
		[]string{"node", "-e", nodeFetch, "ADDRESS", "CERT"},
		[]string{"node", "-e", nodeFetch, "ADDRESS"},
		"certificate"},
}

// VERIFY_X509_STRICT is how Python checks by itself from version 3.13 on.
const pythonFetch = `
import http.client, ssl, sys
context = ssl.create_default_context(cafile=sys.argv[2] if len(sys.argv) > 2 else None)
context.verify_flags |= ssl.VERIFY_X509_STRICT
connection = http.client.HTTPSConnection(sys.argv[1], context=context, timeout=20)
connection.request("GET", "/")
print(connection.getresponse().read().decode())`

const nodeFetch = `
const [address, cert] = process.argv.slice(1);
const options = cert ? { ca: require("fs").readFileSync(cert) } : {};
require("https").get("https://" + address + "/", options, (r) => r.pipe(process.stdout))
  .on("error", (e) => { console.error(e.code, e.message); process.exit(1); });`

// Real programs, not only Go, trust the certificate once they are given it; and
// with it, none of them trusts a certificate that someone signed with Fipni's
// stolen key. The two servers differ in nothing but their certificate.
func TestRealProgramsTrustOnlyFipni(t *testing.T) {
	if runtime.GOOS != "linux" {
		// The Mac's own programs are asked by scripts/mac-cert.sh instead.
		t.Skip("the programs differ too much between systems")
	}
	dir := t.TempDir()
	c, err := Load(dir, []string{"127.0.0.1"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	own := serve(t, c.TLSConfig())
	forged := serve(t, &tls.Config{Certificates: []tls.Certificate{forge(t, c)}})

	tried := 0
	for _, p := range programs {
		if _, err := exec.LookPath(p.name); err != nil {
			t.Logf("%s is not on this computer: not tried", p.name)
			continue
		}
		tried++
		if said, ok := fetch(t, p.with, own, File(dir)); !ok {
			t.Errorf("%s refused Fipni's certificate, though it was given it:\n%s", p.name, said)
		}
		if said, ok := fetch(t, p.alone, own, ""); ok || !strings.Contains(said, p.refuse) {
			t.Errorf("%s was not given the certificate, and did not refuse it for that:\n%s", p.name, said)
		}
		if said, ok := fetch(t, p.with, forged, File(dir)); ok || !strings.Contains(said, p.refuse) {
			t.Errorf("%s did not refuse a certificate signed with the stolen key:\n%s", p.name, said)
		}
	}
	if tried == 0 {
		t.Skip("none of the programs is on this computer")
	}
}

// serve answers every request with the same page and returns its address.
func serve(t *testing.T, config *tls.Config) string {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, answer)
	}))
	s.TLS = config
	s.Config.ErrorLog = log.New(io.Discard, "", 0) // refusals are expected here
	s.StartTLS()
	t.Cleanup(s.Close)
	return s.Listener.Addr().String()
}

// forge makes a certificate for the same address with another key, and signs it
// with Fipni's. It names Fipni's certificate as its issuer and brings it along,
// as a real chain would.
func forge(t *testing.T, c *Certificate) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(7),
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		// Everything a strict program looks for, so that who signed it is the
		// only thing wrong with it.
		BasicConstraintsValid: true,
		SubjectKeyId:          []byte("the forged certificate"),
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)}}
	template.Subject.CommonName = "forged"
	der, err := x509.CreateCertificate(rand.Reader, template, c.pair.Leaf, &key.PublicKey, c.pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der, c.pair.Certificate[0]}, PrivateKey: key}
}

// fetch runs one program and reports what it said and whether it got the page.
func fetch(t *testing.T, command []string, address, cert string) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	args := make([]string, len(command))
	for i, a := range command {
		args[i] = strings.NewReplacer("ADDRESS", address, "CERT", cert).Replace(a)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.WaitDelay = 5 * time.Second
	// A certificate that this computer's owner added to a program must not
	// change the answer.
	for _, v := range os.Environ() {
		switch name, _, _ := strings.Cut(v, "="); name {
		case "NODE_EXTRA_CA_CERTS", "NODE_OPTIONS", "SSL_CERT_FILE", "SSL_CERT_DIR", "CURL_CA_BUNDLE":
		default:
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Stdin = strings.NewReader("GET / HTTP/1.0\r\n\r\n") // only openssl reads it
	out, err := cmd.CombinedOutput()
	return string(out), err == nil && strings.Contains(string(out), answer)
}
