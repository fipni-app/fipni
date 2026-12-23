package cli

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/tlscert"
)

func certificateDir(dataDir string) string { return filepath.Join(dataDir, "tls") }

// certificateNames are what the certificate must cover (names): the address in
// network_listen and every host name in network_names.
//
// With any IP there is no one address, and a certificate cannot say "any". A new
// one then also covers (also) every private address this computer has now, and
// this computer's own 127.0.0.1 and localhost, where any IP listens too. They
// can change by themselves, say when a laptop joins another network, so a
// certificate without them is no reason not to start: sayUncovered tells the
// person instead.
func certificateNames(settings config.Config) (names, also []string, err error) {
	host, _, err := net.SplitHostPort(settings.NetworkListen)
	if err != nil {
		return nil, nil, err
	}
	if !config.AnyIP(settings.NetworkListen) {
		return append([]string{net.ParseIP(host).String()}, settings.NetworkNames...), nil, nil
	}
	also = anyIPAddresses()
	if len(also) == 0 && len(settings.NetworkNames) == 0 {
		// No network yet, and no name. A certificate made now would be of use to
		// no other computer, and it is never replaced: Load refuses to make one.
		return nil, nil, nil
	}
	return settings.NetworkNames, append(also, thisComputersOwn()...), nil
}

// thisComputersOwn is where any IP is found on this computer itself, whatever
// network it is on.
func thisComputersOwn() []string { return []string{"127.0.0.1", "localhost"} }

// networkCertificate loads the certificate, making it the first time. "serve"
// and "cert" both use it, so they cannot disagree.
func networkCertificate(dataDir string, settings config.Config) (*tlscert.Certificate, error) {
	names, also, err := certificateNames(settings)
	if err != nil {
		return nil, err
	}
	return tlscert.Load(certificateDir(dataDir), names, time.Now(), also...)
}

// sayUncovered names, with any IP, the addresses this computer has now that the
// certificate does not cover: whoever connects there is told not to trust it.
// This computer's own two are told apart, as they do not change with the network:
// they are missing when the certificate is from before any IP was turned on.
func (e env) sayUncovered(settings config.Config, certificate *tlscert.Certificate) {
	if !config.AnyIP(settings.NetworkListen) {
		return // the one address is always covered
	}
	uncovered := slices.DeleteFunc(anyIPAddresses(), certificate.Covers)
	if len(uncovered) > 0 {
		e.say("network_uncovered", strings.Join(uncovered, ", "))
	}
	if uncovered = slices.DeleteFunc(thisComputersOwn(), certificate.Covers); len(uncovered) > 0 {
		e.say("network_uncovered_here", strings.Join(uncovered, ", "), settings.Listen)
	}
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
	certificate, err := networkCertificate(dir, settings)
	if err != nil {
		return e.failed(err)
	}
	e.say("cert_ready", tlscert.File(certificateDir(dir)), strings.Join(certificate.Names(), ", "), e.when(certificate.Expires()), certificate.Fingerprint())
	e.sayUncovered(settings, certificate)
	if certificate.EndsSoon(time.Now()) {
		e.say("cert_ends_soon", e.when(certificate.Expires()))
	}
	return exitOK
}
