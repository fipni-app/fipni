package cli

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/tlscert"
)

func certificateDir(dataDir string) string { return filepath.Join(dataDir, "tls") }

// certificateNames are what the certificate must cover: the address in
// network_listen and every host name in network_names.
func certificateNames(settings config.Config) ([]string, error) {
	host, _, err := net.SplitHostPort(settings.NetworkListen)
	if err != nil {
		return nil, err
	}
	return append([]string{net.ParseIP(host).String()}, settings.NetworkNames...), nil
}

// networkCertificate loads the certificate, making it the first time. "serve"
// and "cert" both use it, so they cannot disagree.
func networkCertificate(dataDir string, settings config.Config) (*tlscert.Certificate, []string, error) {
	names, err := certificateNames(settings)
	if err != nil {
		return nil, nil, err
	}
	certificate, err := tlscert.Load(certificateDir(dataDir), names, time.Now())
	return certificate, names, err
}

// cert is "fipni cert": make or check the certificate from the settings, without
// starting the server or opening any network port.
func (e env) cert(args []string) int {
	dir, _, ok := e.parse("cert", args, 0)
	if !ok {
		return exitUsage
	}
	// Settings must already be there, so that a mistyped folder is not created.
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		return e.failed(err)
	}
	settings, err := config.Load(dir)
	if err != nil {
		return e.failed(err)
	}
	if settings.NetworkListen == "" {
		return e.failed(i18n.Err("err_cert_no_network"))
	}
	certificate, names, err := networkCertificate(dir, settings)
	if err != nil {
		return e.failed(err)
	}
	e.say("cert_ready", tlscert.File(certificateDir(dir)), strings.Join(names, ", "), e.when(certificate.Expires()))
	if certificate.EndsSoon(time.Now()) {
		e.say("cert_ends_soon", e.when(certificate.Expires()))
	}
	return exitOK
}
