// Package tlscert makes the certificate for encrypted (HTTPS) connections from
// other computers. It works offline: Fipni signs its own certificate, and each
// client is given that one file (cert.pem) to trust.
//
// There is deliberately no certificate authority. The certificate is marked as
// unable to sign others, so even someone who stole its private key could only
// pose as this Fipni, never as another website. (An earlier design used a
// private authority limited to Fipni's names; Claude Code could not read that
// kind of limit.)
package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

const (
	// A long life, because replacing the certificate means giving every client
	// the new file.
	life = 10 * 365 * 24 * time.Hour
	// warnBefore is when Fipni starts saying that the end is near.
	warnBefore = 90 * 24 * time.Hour
	backdate   = time.Hour // allows for clocks that differ a little
)

// File is the certificate to give to clients. It is not secret.
func File(dir string) string { return filepath.Join(dir, "cert.pem") }

func keyFile(dir string) string { return filepath.Join(dir, "key.pem") }

// ErrNames means the certificate was not made for one of the wanted names.
var ErrNames = i18n.Err("err_cert_names")

// Certificate is the loaded certificate and key.
type Certificate struct{ pair tls.Certificate }

// Expires is when clients will stop accepting it.
func (c *Certificate) Expires() time.Time { return c.pair.Leaf.NotAfter }

// Names are the host names and addresses it covers.
func (c *Certificate) Names() []string {
	names := slices.Clone(c.pair.Leaf.DNSNames)
	for _, ip := range c.pair.Leaf.IPAddresses {
		names = append(names, ip.String())
	}
	return names
}

// Fingerprint is what tells this certificate from every other one: see the
// function Fingerprint.
func (c *Certificate) Fingerprint() string { return Fingerprint(c.pair.Leaf) }

// Fingerprint is a certificate's SHA-256, as 64 hexadecimal digits. Nobody can make
// another certificate with the same one, so whoever has it from the person can take
// the certificate itself from the network ("fipni connect"). It is not secret.
func Fingerprint(certificate *x509.Certificate) string {
	return fmt.Sprintf("%x", sha256.Sum256(certificate.Raw))
}

// ParseFingerprint reads a fingerprint as people and programs write it: small or
// capital letters, with or without colons between the pairs and "sha256:" in front.
// All of it must be there: the first digits alone could be imitated.
func ParseFingerprint(text string) (string, bool) {
	digits := strings.ToLower(strings.TrimSpace(text))
	digits = strings.ReplaceAll(strings.TrimPrefix(digits, "sha256:"), ":", "")
	if bytes, err := hex.DecodeString(digits); err != nil || len(bytes) != sha256.Size {
		return "", false
	}
	return digits, true
}

// PEM is a certificate as the text of a file such as cert.pem.
func PEM(certificate *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw})
}

// Look reads the certificate in dir as a client sees it, without its key, and makes
// nothing. It is for telling people about it: it cannot serve.
func Look(dir string) (*Certificate, error) {
	data, err := os.ReadFile(File(dir))
	if err != nil {
		return nil, err
	}
	leaf, err := Read(data)
	if err != nil {
		return nil, err
	}
	return &Certificate{tls.Certificate{Leaf: leaf}}, nil
}

// Read is the first certificate in the text of a file such as cert.pem.
func Read(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, i18n.Err("err_cert_none")
	}
	return x509.ParseCertificate(block.Bytes)
}

// Covers says whether clients that use this name or address accept it.
func (c *Certificate) Covers(name string) bool {
	if ip := net.ParseIP(name); ip != nil {
		return slices.ContainsFunc(c.pair.Leaf.IPAddresses, ip.Equal)
	}
	return slices.Contains(c.pair.Leaf.DNSNames, name)
}

// EndsSoon reports whether a person should replace it.
func (c *Certificate) EndsSoon(now time.Time) bool { return now.Add(warnBefore).After(c.Expires()) }

// TLSConfig is the server's encryption settings.
func (c *Certificate) TLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{c.pair}}
}

// Load reads the certificate in dir, making it the first time, or again when
// only its key is there. names are the host names and IP addresses that
// clients will use; one it does not cover is an error. A new certificate also
// covers those in also, but one that is already there need not: they are this
// computer's own addresses, which can change by themselves. An existing
// certificate is never replaced, because that would cut off every client; a
// person does that by moving the folder away.
func Load(dir string, names []string, now time.Time, also ...string) (*Certificate, error) {
	_, certErr := os.Lstat(File(dir))
	_, keyErr := os.Lstat(keyFile(dir))
	if errors.Is(certErr, fs.ErrNotExist) && keyErr == nil {
		// A key with no certificate: making the pair stopped between its two
		// files (the key is written first), say at a power cut. No client can
		// know a certificate that was never written, so both are made again.
		if err := os.Remove(keyFile(dir)); err != nil {
			return nil, err
		}
		keyErr = fs.ErrNotExist
	}
	if errors.Is(certErr, fs.ErrNotExist) && errors.Is(keyErr, fs.ErrNotExist) {
		if err := create(dir, slices.Concat(names, also), now); err != nil {
			return nil, err
		}
	}
	replace := i18n.Err("err_cert_replace", dir)
	pair, err := tls.LoadX509KeyPair(File(dir), keyFile(dir))
	if err != nil {
		return nil, i18n.Err("err_cert_damaged", replace, err)
	}
	if now.After(pair.Leaf.NotAfter) {
		return nil, i18n.Err("err_cert_expired", replace)
	}
	certificate := &Certificate{pair}
	for _, name := range names {
		if !certificate.Covers(name) {
			return nil, i18n.Err("err_cert_not_covered", ErrNames, name, replace)
		}
	}
	return certificate, nil
}

func create(dir string, names []string, now time.Time) error {
	if len(names) == 0 {
		return i18n.Err("err_cert_no_names")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	number, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return err
	}
	template := &x509.Certificate{
		SerialNumber: number,
		// The random part tells two installs' certificates apart.
		Subject:   pkix.Name{CommonName: fmt.Sprintf("Fipni %x", number.Bytes()[:4])},
		NotBefore: now.Add(-backdate),
		NotAfter:  now.Add(life),
		// No KeyUsage, on purpose. The Mac's own python3 and openssl (LibreSSL)
		// refuse a certificate that signed itself, as this one did, when it has
		// a key usage without "may sign certificates". Adding that would let a
		// stolen key pose as any website; with no such line, they have nothing
		// to object to, and IsCA below still says that it may not sign.
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
		},
		// "Not an authority": nothing signed with this key will be trusted.
		BasicConstraintsValid: true,
		IsCA:                  false,
	}
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] { // say, two network cards with the same address
			continue
		}
		seen[name] = true
		if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, name)
		}
	}
	// The identifiers help some clients match the certificate to its issuer,
	// which here is itself.
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return err
	}
	id := sha256.Sum256(public)
	template.SubjectKeyId, template.AuthorityKeyId = id[:20], id[:20]
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := writeNew(keyFile(dir), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})); err != nil {
		return err
	}
	return writeNew(File(dir), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// writeNew creates a file that only this user can read. It never replaces one.
func writeNew(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}
