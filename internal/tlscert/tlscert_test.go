package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

var names = []string{"192.0.2.10", "fipni.example.test"}

func load(t *testing.T, dir string) *Certificate {
	t.Helper()
	c, err := Load(dir, names, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// trusted is what a client holds after being given cert.pem.
func trusted(t *testing.T, dir string) *x509.CertPool {
	t.Helper()
	data, err := os.ReadFile(File(dir))
	if err != nil {
		t.Fatal(err)
	}
	p := x509.NewCertPool()
	if !p.AppendCertsFromPEM(data) {
		t.Fatal("no certificate in cert.pem")
	}
	return p
}

func verify(leaf *x509.Certificate, roots, between *x509.CertPool, name string) error {
	_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: between, DNSName: name})
	return err
}

func TestCertificate(t *testing.T) {
	dir := t.TempDir()
	leaf := load(t, dir).pair.Leaf
	for _, name := range names {
		if err := verify(leaf, trusted(t, dir), nil, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"other.example.test", "192.0.2.11"} {
		if verify(leaf, trusted(t, dir), nil, name) == nil {
			t.Errorf("%s should not be accepted", name)
		}
	}
	if leaf.IsCA || leaf.KeyUsage&x509.KeyUsageCertSign != 0 || !leaf.BasicConstraintsValid {
		t.Error("the certificate must not be able to sign others")
	}
	// Claude Code refuses certificates that carry this kind of restriction.
	if len(leaf.PermittedDNSDomains)+len(leaf.PermittedIPRanges) != 0 {
		t.Error("name constraints are back")
	}
	if runtime.GOOS != "windows" {
		for _, f := range []string{"cert.pem", "key.pem"} {
			if info, err := os.Stat(filepath.Join(dir, f)); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%s: %v %v", f, info.Mode().Perm(), err)
			}
		}
	}
}

// The Mac's own python3 and openssl (LibreSSL) refuse a certificate that signed
// itself and has a key usage line without "may sign certificates". Saying that
// it may sign would be worse, so there must be no such line at all. The other
// two limits stay: it is no authority, and it is only for a server (Apple's
// programs ask for that one).
func TestNoKeyUsageLine(t *testing.T) {
	leaf := load(t, t.TempDir()).pair.Leaf
	found := map[string]bool{}
	for _, e := range leaf.Extensions {
		found[e.Id.String()] = true
	}
	if found["2.5.29.15"] || leaf.KeyUsage != 0 {
		t.Error("the key usage line is back: the Mac's own python3 and openssl refuse such a certificate")
	}
	if !found["2.5.29.19"] || !leaf.BasicConstraintsValid || leaf.IsCA {
		t.Error("the certificate must still say that it is not an authority")
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || len(leaf.UnknownExtKeyUsage) != 0 {
		t.Errorf("the certificate must be for a server only: %v %v", leaf.ExtKeyUsage, leaf.UnknownExtKeyUsage)
	}
}

// Even with Fipni's private key, nobody can pose as another site to a client that
// trusts Fipni's certificate.
func TestStolenKeyCannotImpersonateOtherSites(t *testing.T) {
	dir := t.TempDir()
	c := load(t, dir)
	stolen := c.pair.PrivateKey.(*ecdsa.PrivateKey)
	newKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, victim := range []string{"bank.example.com", "203.0.113.5", "fipni.example.test"} {
		template := &x509.Certificate{SerialNumber: big.NewInt(7),
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		if ip := net.ParseIP(victim); ip != nil {
			template.IPAddresses = []net.IP{ip}
		} else {
			template.DNSNames = []string{victim}
		}
		der, err := x509.CreateCertificate(rand.Reader, template, c.pair.Leaf, &newKey.PublicKey, stolen)
		if err != nil {
			t.Fatal(err)
		}
		forged, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		if verify(forged, trusted(t, dir), nil, victim) == nil {
			t.Errorf("a certificate for %s signed with the stolen key was accepted", victim)
		}
	}
}

func TestNeverReplacesByItself(t *testing.T) {
	dir := t.TempDir()
	c := load(t, dir)
	before, _ := os.ReadFile(File(dir))
	unchanged := func(when string) {
		t.Helper()
		if after, _ := os.ReadFile(File(dir)); string(after) != string(before) {
			t.Errorf("cert.pem changed %s", when)
		}
	}

	load(t, dir)
	unchanged("on a restart")
	if _, err := Load(dir, names[:1], time.Now()); err != nil {
		t.Errorf("dropping a name is fine: %v", err)
	}
	for _, added := range []string{"new.example.test", "sub.fipni.example.test", "192.0.2.99"} {
		if _, err := Load(dir, append([]string{added}, names...), time.Now()); !errors.Is(err, ErrNames) {
			t.Errorf("%s: %v", added, err)
		}
	}
	unchanged("when names were added")

	if c.EndsSoon(time.Now().Add(9 * 365 * 24 * time.Hour)) {
		t.Error("warned too early")
	}
	if !c.EndsSoon(c.Expires().Add(-30 * 24 * time.Hour)) {
		t.Error("no warning near the end")
	}
	if _, err := Load(dir, names, c.Expires().Add(time.Hour)); err == nil {
		t.Error("an expired certificate must be reported")
	}
	unchanged("after it expired")

	if err := os.Remove(filepath.Join(dir, "key.pem")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, names, time.Now()); err == nil {
		t.Error("a missing key must not be silently replaced")
	}
	unchanged("when the key was missing")
}

// Making the pair can stop between its two files (the key is written first).
// A key with no certificate is then made again, with the certificate, at the
// next start; nobody has to move the folder away.
func TestAKeyWithNoCertificateIsMadeAgain(t *testing.T) {
	for name, key := range map[string]string{"a whole key": "", "a half-written key": "-----BEGIN EC PRIV"} {
		dir := t.TempDir()
		load(t, dir)
		oldKey, _ := os.ReadFile(filepath.Join(dir, "key.pem"))
		if err := os.Remove(File(dir)); err != nil {
			t.Fatal(err)
		}
		if key != "" {
			if err := os.WriteFile(filepath.Join(dir, "key.pem"), []byte(key), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		c, err := Load(dir, names, time.Now())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		newKey, _ := os.ReadFile(filepath.Join(dir, "key.pem"))
		if string(newKey) == string(oldKey) || string(newKey) == key {
			t.Errorf("%s: the old key was kept", name)
		}
		if again := load(t, dir); again.Expires() != c.Expires() {
			t.Errorf("%s: not the same certificate at the next start", name)
		}
	}
}

// With any IP, this computer's own addresses go into a new certificate too. They
// change by themselves, so one that is already there need not cover them, and is
// kept; a name the person asked for it must cover, as ever.
func TestAlsoIsOnlyForANewCertificate(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir, names, time.Now(), "192.0.2.20", "localhost", "192.0.2.20", names[0])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"fipni.example.test", "localhost", "192.0.2.10", "192.0.2.20"}
	if got := c.Names(); !slices.Equal(got, want) {
		t.Errorf("it covers %q, want %q", got, want)
	}
	for _, name := range want {
		if err := verify(c.pair.Leaf, trusted(t, dir), nil, name); err != nil || !c.Covers(name) {
			t.Errorf("%s: %v, Covers says %v", name, err, c.Covers(name))
		}
	}
	for _, name := range []string{"192.0.2.21", "other.example.test", "fipni", ""} {
		if c.Covers(name) {
			t.Errorf("Covers says yes to %q", name)
		}
	}

	before, _ := os.ReadFile(File(dir))
	later, err := Load(dir, names, time.Now(), "192.0.2.99")
	if err != nil {
		t.Fatalf("a new address of this computer's own stops Fipni: %v", err)
	}
	if later.Covers("192.0.2.99") {
		t.Error("it says that it covers an address it does not")
	}
	if _, err := Load(dir, nil, time.Now()); err != nil {
		t.Errorf("no names to ask for: %v", err)
	}
	if _, err := Load(dir, append([]string{"new.example.test"}, names...), time.Now(), "new.example.test"); !errors.Is(err, ErrNames) {
		t.Errorf("a new name: %v", err)
	}
	if after, _ := os.ReadFile(File(dir)); string(after) != string(before) {
		t.Error("cert.pem changed")
	}
}

// A certificate for nothing is of no use to anyone, and it is never replaced: so
// none is made, and the next start can still make a good one.
func TestNoCertificateForNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	if _, err := Load(dir, nil, time.Now()); err == nil {
		t.Fatal("made a certificate that covers nothing")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("something was left behind: %v", err)
	}
}

// The fingerprint is the one that other tools show for the same file, and it is read back
// however they write it. A part of one is no fingerprint: it would fit other certificates.
func TestFingerprint(t *testing.T) {
	dir := t.TempDir()
	c := load(t, dir)
	data, err := os.ReadFile(File(dir))
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := Read(data)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(leaf.Raw)
	want := hex.EncodeToString(sum[:])
	if c.Fingerprint() != want || Fingerprint(leaf) != want {
		t.Errorf("%s and %s, want %s", c.Fingerprint(), Fingerprint(leaf), want)
	}
	if other := load(t, t.TempDir()); other.Fingerprint() == want {
		t.Error("two certificates with one fingerprint")
	}
	if again, err := Read(PEM(leaf)); err != nil || !again.Equal(leaf) {
		t.Errorf("written and read again: %v", err)
	}
	var pairs []string
	for i := 0; i < len(want); i += 2 {
		pairs = append(pairs, want[i:i+2])
	}
	colons := strings.ToUpper(strings.Join(pairs, ":"))
	for _, text := range []string{want, strings.ToUpper(want), colons, "sha256:" + want, "SHA256:" + colons} {
		if got, ok := ParseFingerprint(text); !ok || got != want {
			t.Errorf("%s: %s, %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "sha256:", want[:62], want[1:], want + "00", want[:63] + "g", "sha1:" + want} {
		if got, ok := ParseFingerprint(text); ok || got != "" {
			t.Errorf("%q is taken as %q", text, got)
		}
	}
}

// Look only looks: where there is no certificate it says so and makes none, or an invite
// would make one for whatever address there is at that moment.
func TestLookMakesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	if _, err := Look(dir); err == nil {
		t.Error("it found a certificate where there is none")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("something was made: %v", err)
	}
	made := load(t, dir)
	found, err := Look(dir)
	if err != nil || found.Fingerprint() != made.Fingerprint() || !found.Covers(names[0]) || found.Covers("192.0.2.99") {
		t.Errorf("the certificate that is there: %v", err)
	}
	for name, text := range map[string]string{"no certificate": "precious", "a private key": "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n",
		"a broken one": "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"} {
		_, err := Read([]byte(text))
		if err == nil {
			t.Fatalf("%s is read as a certificate", name)
		}
		// Go's own words for a key, "malformed certificate", would send people looking for damage.
		if says := err.Error() == i18n.Err("err_cert_none").Error(); says != (name != "a broken one") {
			t.Errorf("%s: %v", name, err)
		}
		if err := os.WriteFile(File(dir), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Look(dir); err == nil {
			t.Errorf("Look takes %s", name)
		}
	}
}
