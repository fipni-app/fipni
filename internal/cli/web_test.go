package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
)

// "fipni web" prints a one-time link to the web page, for this computer and,
// when there is one, the network address; the link works once.
func TestWebPrintsALinkThatWorksOnce(t *testing.T) {
	in := newInstall(t)
	code, out, errs := in.fipni("en", "web")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	links := regexp.MustCompile(`(?m)^    (\S+)/web/login\?code=(fipni_login_[0-9a-f]{40})$`).FindAllStringSubmatch(out, -1)
	if len(links) != 1 || links[0][1] != "http://127.0.0.1:8765" {
		t.Fatalf("links: %q\n%s", links, out)
	}
	contains(t, "web", out, "It works once", "Treat it like a password")
	if _, _, err := in.service.WebLogin(links[0][2], core.WebClient{}); err != nil {
		t.Errorf("the printed link does not work: %v", err)
	}
	if _, _, err := in.service.WebLogin(links[0][2], core.WebClient{}); err == nil {
		t.Error("the printed link worked twice")
	}

	// With a network address, a second link for it, with the same code.
	if err := os.WriteFile(filepath.Join(in.dir, "config.json"), []byte(`{"network_listen":"10.0.0.5:8766"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs = in.fipni("es", "web")
	if code != exitOK {
		t.Fatalf("with a network address: exit %d: %s", code, errs)
	}
	links = regexp.MustCompile(`(?m)^    (\S+)/web/login\?code=(fipni_login_[0-9a-f]{40})$`).FindAllStringSubmatch(out, -1)
	if len(links) != 2 || links[0][1] != "http://127.0.0.1:8765" || links[1][1] != "https://10.0.0.5:8766" || links[0][2] != links[1][2] {
		t.Fatalf("links: %q\n%s", links, out)
	}
	contains(t, "web es", out, "Sirve una sola vez", "Desde otro ordenador")
}

// With no Fipni running, "fipni web" makes no link: another program could be
// answering at Fipni's address and would get it.
func TestWebMakesNoLinkWhileFipniIsStopped(t *testing.T) {
	in := newInstall(t)
	in.store.Close()
	for _, lang := range []string{"en", "es"} {
		code, out, errs := in.fipni(lang, "web")
		if code != exitFailed || strings.Contains(out+errs, "fipni_login_") {
			t.Fatalf("%s: exit %d\n%s\n%s", lang, code, out, errs)
		}
		contains(t, lang, errs, map[string]string{"en": "No Fipni is running", "es": "No hay ningún Fipni en marcha"}[lang], "127.0.0.1:8765")
	}
}
