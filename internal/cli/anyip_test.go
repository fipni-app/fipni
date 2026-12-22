package cli

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
)

const anyIPConfig = `{"network_listen":"0.0.0.0:8766","network_names":["nas"]}`

func writeFile(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// certificate is cert.pem, as another computer gets it.
func certificate(t *testing.T, dir string) (leaf *x509.Certificate, file string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "tls", "cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	leaf, err = x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return leaf, string(data)
}

// The certificate made for any IP covers the names, every private IPv4 address of
// this computer and the computer itself; never a public address, nor one of
// IPv6, where any IP does not listen.
func TestAnyIPsCertificate(t *testing.T) {
	fakeAddresses(t, "127.0.0.1/8", "::1/128", "192.168.1.5/24", "100.64.1.2/10", "203.0.113.7/24", "169.254.3.4/16",
		"fd00::5/64", "2001:db8::9/64", "192.168.1.5/24")
	in := newInstall(t)
	writeFile(t, in.dir, anyIPConfig)
	code, out, errs := in.fipni("en", "cert")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "cert", out, "It covers: nas, localhost, 192.168.1.5, 100.64.1.2, 127.0.0.1\n")
	if strings.Contains(out, "does not cover") {
		t.Errorf("a new certificate lacks something:\n%s", out)
	}
	leaf, first := certificate(t, in.dir)
	for _, name := range []string{"nas", "localhost", "192.168.1.5", "100.64.1.2", "127.0.0.1"} {
		if err := leaf.VerifyHostname(name); err != nil {
			t.Error(err)
		}
	}
	for _, name := range []string{"203.0.113.7", "169.254.3.4", "fd00::5", "2001:db8::9", "0.0.0.0", "192.168.1.6"} {
		if leaf.VerifyHostname(name) == nil {
			t.Errorf("it covers %s", name)
		}
	}

	// The computer moves to another network: Fipni goes on with the same
	// certificate, and says which address it lacks, and only that one.
	fakeAddresses(t, "127.0.0.1/8", "192.168.7.7/24", "100.64.1.2/10", "fd00::5/64")
	for lang, want := range map[string]string{
		"en": "Careful: Fipni's certificate does not cover 192.168.7.7, an address",
		"es": "Atención: el certificado de Fipni no cubre 192.168.7.7, una dirección",
	} {
		code, out, errs = in.fipni(lang, "cert")
		if code != exitOK {
			t.Fatalf("after moving: exit %d: %s", code, errs)
		}
		contains(t, "cert after moving", out, want)
	}
	if _, now := certificate(t, in.dir); now != first {
		t.Error("the certificate was replaced")
	}

	// A name is something the person asked for: it must be covered.
	writeFile(t, in.dir, `{"network_listen":"0.0.0.0:8766","network_names":["nas","added"]}`)
	if code, _, errs = in.fipni("en", "cert"); code == exitOK || !strings.Contains(errs, `"added"`) {
		t.Errorf("a new name: exit %d: %s", code, errs)
	}
}

// Whoever used one address and changes to any IP keeps the certificate that the
// other computers already have.
func TestFromOneAddressToAnyIP(t *testing.T) {
	fakeAddresses(t, "192.168.1.5/24", "100.64.1.2/10")
	in := newInstall(t)
	writeFile(t, in.dir, `{"network_listen":"192.168.1.5:8766","network_names":["nas"]}`)
	if code, out, errs := in.fipni("en", "cert"); code != exitOK || !strings.Contains(out, "It covers: nas, 192.168.1.5\n") {
		t.Fatalf("one address: exit %d: %s%s", code, out, errs)
	}
	_, first := certificate(t, in.dir)
	writeFile(t, in.dir, anyIPConfig)
	code, out, errs := in.fipni("en", "cert")
	if code != exitOK || !strings.Contains(out, "does not cover 100.64.1.2,") {
		t.Errorf("any IP: exit %d: %s%s", code, out, errs)
	}
	// This computer itself is missing in it too, and is told of apart: it is no
	// address that came later. With one address there is nothing to tell.
	contains(t, "any IP", out, "does not cover 127.0.0.1, localhost: it was made before any IP", "go on using http://127.0.0.1:8765:")
	if _, out, _ = in.fipni("es", "cert"); !strings.Contains(out, "no cubre 127.0.0.1, localhost: se creó antes de activar cualquier IP") {
		t.Errorf("any IP, es: %s", out)
	}
	if _, now := certificate(t, in.dir); now != first {
		t.Error("the certificate was replaced")
	}
	writeFile(t, in.dir, `{"network_listen":"192.168.1.5:8766","network_names":["nas"]}`)
	if code, out, errs := in.fipni("en", "cert"); code != exitOK || strings.Contains(out, "does not cover") {
		t.Errorf("one address again: exit %d: %s%s", code, out, errs)
	}
	// And back to another one: it must be covered, or Fipni does not start.
	writeFile(t, in.dir, `{"network_listen":"100.64.1.2:8766"}`)
	if code, _, errs := in.fipni("en", "cert"); code == exitOK || !strings.Contains(errs, `"100.64.1.2"`) {
		t.Errorf("one address that is not covered: exit %d: %s", code, errs)
	}
}

// Without a network and without a name there is nothing to put in the
// certificate, and one is never replaced: so none is made until there is.
func TestAnyIPWaitsForANetwork(t *testing.T) {
	fakeAddresses(t, "127.0.0.1/8", "203.0.113.7/24", "fd00::5/64")
	in := newInstall(t)
	writeFile(t, in.dir, `{"network_listen":"0.0.0.0:8766"}`)
	for lang, want := range map[string]string{"en": "no private IPv4 address right now", "es": "no tiene ahora ninguna dirección IPv4 privada"} {
		if code, _, errs := in.fipni(lang, "cert"); code == exitOK || !strings.Contains(errs, want) {
			t.Errorf("%s: exit %d: %s", lang, code, errs)
		}
	}
	if _, err := os.Stat(filepath.Join(in.dir, "tls")); !os.IsNotExist(err) {
		t.Fatalf("a certificate was begun: %v", err)
	}
	fakeAddresses(t, "127.0.0.1/8", "192.168.1.5/24")
	if code, out, errs := in.fipni("en", "cert"); code != exitOK || !strings.Contains(out, "It covers: localhost, 192.168.1.5, 127.0.0.1\n") {
		t.Errorf("with a network: exit %d: %s%s", code, out, errs)
	}
	// Once it is there, being offline is no reason not to start.
	fakeAddresses(t, "127.0.0.1/8")
	if code, _, errs := in.fipni("en", "cert"); code != exitOK {
		t.Errorf("offline later: exit %d: %s", code, errs)
	}
}

// In a container Fipni sees only the container's address, so the person gives
// this computer's own in network_names. The certificate covers it, and it is a
// place to connect to; one that Fipni does see is named once.
func TestAnAddressThatFipniCannotSee(t *testing.T) {
	fakeAddresses(t, "127.0.0.1/8", "172.18.0.2/16")
	dir := t.TempDir()
	code, _, errs := setup(t, "en", dir, "apply", "--network-listen", "0.0.0.0:8766", "--network-names", "localhost, 192.168.1.20,172.18.0.2,fd00::5")
	if code != exitOK {
		t.Fatalf("setup apply: exit %d: %s", code, errs)
	}
	settings, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := networkCertificate(dir, settings); err != nil {
		t.Fatal(err)
	}
	leaf, _ := certificate(t, dir)
	for _, name := range []string{"localhost", "127.0.0.1", "192.168.1.20", "172.18.0.2", "fd00::5"} {
		if err := leaf.VerifyHostname(name); err != nil {
			t.Error(err)
		}
	}
	if leaf.VerifyHostname("192.168.1.21") == nil {
		t.Error("it covers an address that nobody gave")
	}
	// Nothing listens on IPv6 with any IP, so that address is no place to go to.
	got := networkPlaces(settings, "8766")
	if here, others := []string{"localhost:8766"}, []string{"192.168.1.20:8766", "172.18.0.2:8766"}; !slices.Equal(got.here, here) || !slices.Equal(got.others, others) {
		t.Errorf("places: %q, want %q and %q", got, here, others)
	}
	// The container is made again and gets another address: the one that was
	// given goes on, and the new one is only told of.
	fakeAddresses(t, "127.0.0.1/8", "172.18.0.3/16")
	if _, err := networkCertificate(dir, settings); err != nil {
		t.Errorf("after the container's address changed: %v", err)
	}
	// An address that is added later is asked for, so it must be covered.
	settings.NetworkNames = append(settings.NetworkNames, "192.168.1.21")
	if _, err := networkCertificate(dir, settings); err == nil || !strings.Contains(err.Error(), `"192.168.1.21"`) {
		t.Errorf("an address that the certificate lacks: %v", err)
	}
	// A public address is refused, and nothing is saved.
	other := t.TempDir()
	for lang, want := range map[string]string{"en": "nor a private address", "es": "ni una dirección privada"} {
		code, _, errs := setup(t, lang, other, "apply", "--network-listen", "0.0.0.0:8766", "--network-names", "203.0.113.7")
		if _, err := os.Stat(filepath.Join(other, "config.json")); code == exitOK || !strings.Contains(errs, want) || !os.IsNotExist(err) {
			t.Errorf("%s, a public address: exit %d: %s (%v)", lang, code, errs, err)
		}
	}
}

// "fipni web" gives a link for each place where another computer finds Fipni:
// 0.0.0.0 is no address to open.
func TestWebLinksWithAnyIP(t *testing.T) {
	fakeAddresses(t, "127.0.0.1/8", "192.168.1.5/24", "203.0.113.7/24", "fd00::5/64")
	in := newInstall(t)
	writeFile(t, in.dir, anyIPConfig)
	code, out, errs := in.fipni("en", "web")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	var got []string
	codes := map[string]bool{}
	for _, link := range regexp.MustCompile(`(?m)^    (\S+)\?code=(fipni_login_[0-9a-f]{40})$`).FindAllStringSubmatch(out, -1) {
		got, codes[link[2]] = append(got, link[1]), true
	}
	want := []string{"http://127.0.0.1:8765/web/login", "https://nas:8766/web/login", "https://192.168.1.5:8766/web/login",
		"http://127.0.0.1:8765/web/setup", "https://nas:8766/web/setup", "https://192.168.1.5:8766/web/setup"}
	if !slices.Equal(got, want) || len(codes) != 1 {
		t.Errorf("links, with %d codes: %q\n%s", len(codes), got, out)
	}
	contains(t, "web", out, "From another computer", "all the same one-time link")
	if strings.Contains(out, "On this computer, encrypted") {
		t.Errorf("words about localhost without a link:\n%s", out)
	}

	// Nowhere to go yet: no words about another computer without a link.
	fakeAddresses(t, "127.0.0.1/8")
	writeFile(t, in.dir, `{"network_listen":"0.0.0.0:8766"}`)
	if code, out, errs = in.fipni("en", "web"); code != exitOK || strings.Contains(out, "https://") || strings.Contains(out, "another computer") {
		t.Errorf("offline: exit %d: %s%s", code, out, errs)
	}
}

// localhost is another computer's own there, and whatever listens on it would get
// the code of a one-time link. So a link with it is never among those for other
// computers. It is not left out: in a container it is the one that works.
func TestNoLinkSendsAnotherComputerToItself(t *testing.T) {
	const page = `(?m)^    https?://(\S+)/web/%s\?code=`
	for _, c := range []struct {
		what, config, lang string
		here, others       []string
	}{
		{"a container", `{"network_listen":"0.0.0.0:8766","network_names":["localhost","127.0.0.1","fipni.localhost","::1","mypc","fd00::5"]}`, "en",
			[]string{"127.0.0.1:8765", "localhost:8766", "127.0.0.1:8766", "fipni.localhost:8766"}, []string{"mypc:8766", "172.18.0.2:8766"}},
		{"a container, only localhost", `{"network_listen":"0.0.0.0:8766","network_names":["localhost"]}`, "es",
			[]string{"127.0.0.1:8765", "localhost:8766"}, []string{"172.18.0.2:8766"}},
		{"one address, this computer's own", `{"network_listen":"127.0.0.1:8766"}`, "en", []string{"127.0.0.1:8765", "127.0.0.1:8766"}, nil},
		{"one address, IPv6", `{"network_listen":"[fd00::5]:8766"}`, "en", []string{"127.0.0.1:8765"}, []string{"[fd00::5]:8766"}},
	} {
		fakeAddresses(t, "127.0.0.1/8", "172.18.0.2/16")
		in := newInstall(t)
		writeFile(t, in.dir, c.config)
		code, out, errs := in.fipni(c.lang, "web")
		if code != exitOK {
			t.Fatalf("%s: exit %d: %s", c.what, code, errs)
		}
		another := map[string]string{"en": "From another computer, use", "es": "Desde otro ordenador, usa"}[c.lang]
		login, setup, both := strings.Cut(out, i18n.New(c.lang).T("web_link_setup"))
		if !both {
			t.Fatalf("%s: no setup link:\n%s", c.what, out)
		}
		for path, part := range map[string]string{"login": login, "setup": setup} {
			here, others, _ := strings.Cut(part, another)
			for _, side := range []struct {
				what, text string
				want       []string
			}{{"here", here, c.here}, {"others", others, c.others}} {
				var got []string
				for _, m := range regexp.MustCompile(fmt.Sprintf(page, path)).FindAllStringSubmatch(side.text, -1) {
					got = append(got, m[1])
				}
				if !slices.Equal(got, side.want) {
					t.Errorf("%s, %s, %s: %q, want %q\n%s", c.what, path, side.what, got, side.want, out)
				}
			}
		}
	}
}

// A network connection that is turned off can keep its address, and
// no other computer finds Fipni there. One that cannot be read is passed over.
func TestAddressesOfWhatIsTurnedOn(t *testing.T) {
	on := map[string]string{"lo": "127.0.0.1", "home": "192.168.1.5", "off": "192.168.60.6", "gone": ""}
	got := addressesOn([]net.Interface{{Name: "lo", Flags: net.FlagUp | net.FlagLoopback}, {Name: "off", Flags: net.FlagBroadcast},
		{Name: "gone", Flags: net.FlagUp}, {Name: "home", Flags: net.FlagUp | net.FlagBroadcast}},
		func(i *net.Interface) ([]net.Addr, error) {
			if on[i.Name] == "" {
				return nil, errors.New("no such connection")
			}
			return []net.Addr{&net.IPNet{IP: net.ParseIP(on[i.Name]), Mask: net.CIDRMask(24, 32)}}, nil
		})
	var said []string
	for _, a := range got {
		said = append(said, a.on+" "+a.ip.String())
	}
	if want := []string{"lo 127.0.0.1", "home 192.168.1.5"}; !slices.Equal(said, want) {
		t.Errorf("%q, want %q", said, want)
	}
}

// What "fipni serve" says at the start.
func TestServeSaysWhereAnyIPIs(t *testing.T) {
	said := func(lang, listen string, cidrs ...string) string {
		fakeAddresses(t, cidrs...)
		var out bytes.Buffer
		settings := config.Default()
		settings.NetworkListen = listen
		env{stdout: &out, text: i18n.New(lang)}.sayNetwork(settings, networkPlaces(settings, "8766"), "CERT")
		return out.String()
	}
	const anyIP, home, public = "0.0.0.0:8766", "192.168.1.5/24", "203.0.113.7/24"
	contains(t, "a home network", said("en", anyIP, home, "100.64.1.2/10"), "Any IP is on",
		"Other computers connect, encrypted, at https://192.168.1.5:8766, https://100.64.1.2:8766. Give them the certificate file CERT")
	contains(t, "a public address", said("en", anyIP, home, public), "Careful: this computer has a public internet address, 203.0.113.7.")
	contains(t, "a public address es", said("es", anyIP, home, public), "Cualquier IP está activada", "dirección pública de internet, 203.0.113.7.")
	contains(t, "offline", said("en", anyIP, "127.0.0.1/8"), "Any IP is on", "no private IPv4 address right now", "is CERT")
	for what, out := range map[string]string{
		"no public address":              said("en", anyIP, home, "127.0.0.1/8", "169.254.3.4/16", "2001:db8::9/64"),
		"one address, with a public one": said("en", "192.168.1.5:8766", home, public),
	} {
		if strings.Contains(out, "public internet address,") {
			t.Errorf("%s: %s", what, out)
		}
	}
	if out := said("en", "192.168.1.5:8766", home, "100.64.1.2/10"); out !=
		"Other computers connect, encrypted, at https://192.168.1.5:8766. Give them the certificate file CERT (see docs/network.md).\n" {
		t.Errorf("with one address nothing changes: %s", out)
	}
	// This computer's own address is no place for others, nor a missing network.
	for lang, want := range map[string]string{"en": "On this computer, encrypted connections also work at https://127.0.0.1:8766, with the certificate file CERT.\n",
		"es": "En este ordenador, las conexiones cifradas también funcionan en https://127.0.0.1:8766, con el archivo de certificado CERT.\n"} {
		if out := said(lang, "127.0.0.1:8766", home); out != want {
			t.Errorf("%s, this computer's own address: %s", lang, out)
		}
	}
}

// Any IP is an answer of the wizard (the maintainer, 2026-12-22). It says what
// that means, and does not call 0.0.0.0 an address that is missing.
func TestSetupApplyAnyIP(t *testing.T) {
	fakeAddresses(t, "192.168.1.5/24", "203.0.113.7/24")
	for _, c := range []struct{ lang, change, careful, public, missing string }{
		{"en", "  network_listen: off -> 0.0.0.0:8766\n", "Careful: with any IP, everyone on each network", "a public internet address, 203.0.113.7.", "is not one of"},
		{"es", "  network_listen: off -> 0.0.0.0:8766\n", "Atención: con cualquier IP, todos los que estén", "dirección pública de internet, 203.0.113.7.", "no es ahora una"},
	} {
		dir := t.TempDir()
		code, out, errs := setup(t, c.lang, dir, "apply", "--network-listen", "0.0.0.0:8766")
		if code != exitOK || errs != "" {
			t.Fatalf("%s: exit %d: %s", c.lang, code, errs)
		}
		contains(t, c.lang, out, c.change, c.careful, c.public)
		if strings.Contains(out, c.missing) {
			t.Errorf("%s: 0.0.0.0 is called a missing address:\n%s", c.lang, out)
		}
		if s, err := config.Load(dir); err != nil || s.NetworkListen != "0.0.0.0:8766" {
			t.Errorf("%s: saved %q, %v", c.lang, s.NetworkListen, err)
		}
	}
	// One address says nothing of any IP, nor of the public address.
	if _, out, _ := setup(t, "en", t.TempDir(), "apply", "--network-listen", "192.168.1.5:8766"); strings.Contains(out, "Careful") {
		t.Errorf("one address:\n%s", out)
	}
}

// The whole "fipni serve" with any IP, on an install that moved to another
// network after its certificate was made: it starts, and says all of it.
func TestServeAfterMovingToAnotherNetwork(t *testing.T) {
	in := newInstall(t)
	writeFile(t, in.dir, `{"listen":"127.0.0.1:0","network_listen":"0.0.0.0:0","network_names":["nas"]}`)
	fakeAddresses(t, "192.168.1.5/24")
	if code, _, errs := in.fipni("en", "cert"); code != exitOK {
		t.Fatalf("cert: exit %d: %s", code, errs)
	}
	fakeAddresses(t, "192.168.7.7/24", "203.0.113.7/24")
	s := in.serve()
	s.ask()
	said := <-s.ended
	contains(t, "serve", said, "exit 0\n", "Any IP is on", "does not cover 192.168.7.7,", "a public internet address, 203.0.113.7.")
	if !regexp.MustCompile(`at https://nas:(\d+), https://192\.168\.7\.7:\d+\. Give them`).MatchString(said) {
		t.Errorf("it does not say where other computers find it:\n%s", said)
	}
}
