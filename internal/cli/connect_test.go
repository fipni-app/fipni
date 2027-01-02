package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/tlscert"
)

// A standIn plays Fipni for "connect", and writes down what reaches it.
type standIn struct {
	url  string
	cert *x509.Certificate // over HTTPS
	key  string            // the one key it takes; a join gives it out

	mu      sync.Mutex
	seen    []string // each request: method, path, and "key" when it brought one
	refuses map[string]int
	plain   bool // answers like some other program
	odd     bool // answers like Fipni, until it has a key
	// instead answers one kind of request, written as in seen, in another way
	instead map[string]func(http.ResponseWriter)
}

// mcpReply is what Fipni's MCP answers to "initialize", without its long instructions.
const mcpReply = `{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"tools":{}},"protocolVersion":"2025-06-18","serverInfo":{"name":"fipni","version":"dev"}}}`

// saying is an answer with this status and text.
func saying(status int, text string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { w.WriteHeader(status); io.WriteString(w, text) }
}

func (s *standIn) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

func (s *standIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	line := r.Method + " " + r.URL.Path
	if r.Header.Get("Authorization") != "" {
		line += " key"
	}
	s.seen = append(s.seen, line)
	refuse, plain, instead := s.refuses[r.URL.Path], s.plain, s.instead[line]
	s.mu.Unlock()
	if instead != nil {
		instead(w)
		return
	}
	say := func(status int, v any) { w.WriteHeader(status); json.NewEncoder(w).Encode(v) }
	problem := func(status int, code, message, detail string) {
		say(status, map[string]any{"error": map[string]string{"code": code, "message": message, "detail": detail}})
	}
	switch {
	case plain:
		io.WriteString(w, "<html>a router's page</html>")
	case r.URL.Path == "/api/v1/join":
		if !strings.Contains(string(body), fakeCode) {
			problem(403, "bad_invite", "The code is wrong.", "")
			return
		}
		say(201, map[string]string{"agent": "tester", "key": s.key})
	case r.Header.Get("Authorization") != "Bearer "+s.key:
		problem(401, "unauthorized", "The key is missing, wrong or revoked.", "")
	case s.odd:
		io.WriteString(w, "{}")
	case refuse != 0:
		problem(refuse, "forbidden", "Not allowed.", "put the proxy in trusted_proxies\x1b[2J")
	case r.URL.Path == "/api/v1/agents":
		say(200, map[string]any{"you": "tester", "agents": []string{"tester"}})
	case r.URL.Path == "/mcp" && strings.Contains(string(body), `"initialize"`):
		io.WriteString(w, mcpReply)
	default:
		problem(404, "not_found", "Nothing here.", "")
	}
}

func newStandIn(t *testing.T, encrypted bool) *standIn {
	t.Helper()
	s := &standIn{key: auth.NewKey(), refuses: map[string]int{}}
	server := httptest.NewUnstartedServer(s)
	server.Config.ErrorLog = log.New(io.Discard, "", 0) // refused certificates are expected here
	if encrypted {
		server.StartTLS()
		s.cert = server.Certificate()
	} else {
		server.Start()
	}
	t.Cleanup(server.Close)
	s.url = server.URL
	return s
}

// runConnect runs "fipni connect ARGS" with input as what is typed.
func runConnect(lang string, input io.Reader, args ...string) (code int, stdout, stderr string) {
	getenv := func(name string) string { return map[string]string{"FIPNI_LANG": lang}[name] }
	var out, errs bytes.Buffer
	code = Run(context.Background(), append([]string{"connect"}, args...), getenv, input, &out, &errs)
	return code, out.String(), errs.String()
}

// From an invite code to a key that was tried at both doors, with one command: the code is
// asked for only after Fipni has answered, and the key is in its file and nowhere else.
func TestConnectFromACodeToAWorkingKey(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		fipni, dir := newStandIn(t, encrypted), t.TempDir()
		save := filepath.Join(dir, "tester.key")
		args := []string{"--url", fipni.url, "--save", save}
		if encrypted {
			// As a person may have it: from openssl, in capitals and with colons.
			fp := strings.ToUpper(tlscert.Fingerprint(fipni.cert))
			var pairs []string
			for i := 0; i < len(fp); i += 2 {
				pairs = append(pairs, fp[i:i+2])
			}
			args = append(args, "--fingerprint", "SHA256:"+strings.Join(pairs, ":"))
		}
		asked := -1
		input := &watchedInput{text: strings.NewReader(fakeCode + "\n"), onRead: func() { asked = len(fipni.requests()) }}
		code, out, errs := runConnect("en", input, args...)
		if code != exitOK || !strings.Contains(out, "Joined as tester") || !strings.Contains(out, "for MCP and for REST") {
			t.Fatalf("encrypted %v: exit %d, %s%s", encrypted, code, out, errs)
		}
		if data, err := os.ReadFile(save); err != nil || strings.TrimSpace(string(data)) != fipni.key {
			t.Errorf("the key file: %v", err)
		}
		if strings.Contains(out+errs, fipni.key) || strings.Contains(out+errs, fakeCode) {
			t.Error("the key or the code is printed")
		}
		if asked < 1 {
			t.Errorf("the code was asked for before Fipni had answered (%d requests)", asked)
		}
		seen := fipni.requests()
		if !slices.Equal(seen[asked:], []string{"POST /api/v1/join", "GET /api/v1/agents key", "POST /mcp key"}) {
			t.Errorf("requests: %q", seen)
		}
		for _, r := range seen[:asked] {
			if r != "GET /api/v1/agents" {
				t.Errorf("before the code: %q", r)
			}
		}
		cert := filepath.Join(dir, "fipni-cert.pem")
		data, err := os.ReadFile(cert)
		if !encrypted {
			if err == nil {
				t.Error("a certificate without encryption")
			}
			continue
		}
		block, _ := pem.Decode(data)
		if err != nil || block == nil || !bytes.Equal(block.Bytes, fipni.cert.Raw) || !strings.Contains(out, cert) {
			t.Errorf("the certificate: %v\n%s", err, out)
		}
	}
}

// The same command again needs no code and changes nothing: it tries the key that is there
// and prints the text. That is also how an agent from before gets one.
func TestConnectAgainAsksForNoCode(t *testing.T) {
	fipni, dir := newStandIn(t, true), t.TempDir()
	save := filepath.Join(dir, "k.key")
	if err := os.WriteFile(save, []byte(fipni.key), 0o600); err != nil { // no end of a line: also fine
		t.Fatal(err)
	}
	for range 2 { // the second time the certificate is there too
		input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
		code, out, errs := runConnect("en", input, "--url", fipni.url, "--save", save, "--fingerprint", tlscert.Fingerprint(fipni.cert), "--for", "codex")
		if code != exitOK || input.read || !strings.Contains(out, save+" already holds the key of tester") || !strings.Contains(out, "codex mcp add") {
			t.Fatalf("exit %d, asked %v: %s%s", code, input.read, out, errs)
		}
	}
	if slices.Contains(fipni.requests(), "POST /api/v1/join") {
		t.Error("it joined again")
	}
	if data, _ := os.ReadFile(save); string(data) != fipni.key {
		t.Error("the key file was changed")
	}
}

// A key file that a program would read as more than the key is refused, or "connect" would say
// that the key works and the program would be refused with it. The command that it gives puts
// that right, in a real shell, and leaves the file's rights as they are.
func TestConnectWantsTheKeyAlone(t *testing.T) {
	fipni, folder := newStandIn(t, false), filepath.Join(t.TempDir(), "it's a [folder]")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	save := filepath.Join(folder, "k.key")
	run := func(command string) ([]byte, error) { return exec.Command("sh", "-c", command).CombinedOutput() }
	if thisShell.windows {
		run = func(command string) ([]byte, error) {
			return exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", command).CombinedOutput()
		}
	}
	for name, text := range map[string]string{"Windows' end of a line": "%\r\n", "two ends": "%\n\n", "a space after it": "% \n", "a space before it": " %\n"} {
		text = strings.Replace(text, "%", fipni.key, 1)
		if err := os.WriteFile(save, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		args := []string{"--url", fipni.url, "--save", save}
		for lang, want := range map[string]string{"en": save + " holds something around the key", "es": save + " contiene algo alrededor de la clave"} {
			code, out, errs := runConnect(lang, strings.NewReader(""), args...)
			if code != exitFailed || out != "" || !strings.Contains(errs, want) || !strings.Contains(errs, "\n    "+thisShell.keyAlone(save)+"\n") || strings.Contains(errs, fipni.key) {
				t.Errorf("%s, %s: exit %d: %s%s", name, lang, code, out, errs)
			}
		}
		if len(fipni.requests()) != 0 {
			t.Fatalf("%s: it sent %q", name, fipni.requests())
		}
		if wine() {
			continue
		}
		if said, err := run(thisShell.keyAlone(save)); err != nil || len(said) != 0 {
			t.Fatalf("%s: %v %s", name, err, said)
		}
		if key, err := savedKey(save); err != nil || key != fipni.key {
			t.Errorf("%s, after the command: %v", name, err)
		}
		if info, err := os.Stat(save); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: the file's rights: %v, %v", name, info.Mode(), err)
		}
	}
}

// Nobody else on the computer can open the files that "connect" and "join" make, also in a
// folder where everybody can read what is new. On Windows only the list that the file is made
// with sees to that. A key file that others can open is still used, with a warning, and the
// command in it closes the file.
func TestAKeyFileIsItsOwnersAlone(t *testing.T) {
	fipni, folder := newStandIn(t, true), t.TempDir()
	run := func(command string) error { return exec.Command("sh", "-c", command).Run() }
	if thisShell.windows {
		if wine() {
			t.Skip("this is Wine, which keeps no lists of who may do what")
		}
		run = func(command string) error {
			return exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", command).Run()
		}
		if said, err := exec.Command("icacls", folder, "/grant", "*S-1-5-32-545:(OI)(CI)R").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, said)
		}
	}
	// The known answer: an ordinary new file there is open to others.
	open := filepath.Join(folder, "it's open.key")
	if err := errors.Join(os.WriteFile(open, []byte(fipni.key+"\n"), 0o644), os.Chmod(open, 0o644)); err != nil {
		t.Fatal(err)
	}
	if alone, err := private(open); err != nil || alone {
		t.Fatalf("an ordinary file: private %v, %v", alone, err)
	}

	print, joined := tlscert.Fingerprint(fipni.cert), filepath.Join(folder, "joined.key")
	for _, save := range []string{filepath.Join(folder, "new.key"), joined} {
		var code int
		var out, errs string
		if save == joined {
			copied := filepath.Join(folder, certificateName) // the first round made it
			code, out, errs = runJoin("en", strings.NewReader(fakeCode+"\n"), "--url", fipni.url, "--ca", copied, "--save", save)
		} else {
			code, out, errs = runConnect("en", strings.NewReader(fakeCode+"\n"), "--url", fipni.url, "--fingerprint", print, "--save", save)
		}
		if code != exitOK || strings.Contains(errs, "WARNING") {
			t.Fatalf("%s: exit %d: %s%s", save, code, out, errs)
		}
		if alone, err := private(save); err != nil || !alone {
			t.Errorf("%s: private %v, %v", save, alone, err)
		}
	}
	if alone, err := private(filepath.Join(folder, certificateName)); err != nil || !alone {
		t.Errorf("the certificate, which others could change: private %v, %v", alone, err)
	}

	args := []string{"--url", fipni.url, "--fingerprint", print, "--save", open}
	for lang, want := range map[string]string{"en": "may be able to read the key in " + open, "es": "quizá puedan leer la clave en " + open} {
		code, out, errs := runConnect(lang, strings.NewReader(""), args...)
		if code != exitOK || !strings.Contains(errs, want) || !strings.Contains(errs, "\n    "+thisShell.closeFile(open)+"\n") {
			t.Errorf("%s: exit %d: %s%s", lang, code, out, errs)
		}
	}
	if err := run(thisShell.closeFile(open)); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := runConnect("en", strings.NewReader(""), args...); code != exitOK || errs != "" {
		t.Errorf("after the command: exit %d: %s%s", code, out, errs)
	}
}

// Whoever answers with another certificate gets nothing: no code, no key, not even a
// request, and no file is made. This is what the fingerprint is for.
func TestConnectRefusesAnotherCertificate(t *testing.T) {
	impostor, dir := newStandIn(t, true), t.TempDir()
	real := newCertificate(t, "127.0.0.1")
	withKey := filepath.Join(dir, "there.key")
	if err := os.WriteFile(withKey, []byte(impostor.key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{"en": "is not the one that --fingerprint names", "es": "no es el que nombra --fingerprint"} {
		for _, save := range []string{filepath.Join(dir, "new.key"), withKey} {
			input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
			code, out, errs := runConnect(lang, input, "--url", impostor.url, "--save", save, "--fingerprint", real.Fingerprint())
			if code != exitFailed || out != "" || !strings.Contains(errs, want) || input.read {
				t.Errorf("%s: exit %d, asked %v: %s%s", lang, code, input.read, out, errs)
			}
			// The person must not be handed the impostor's as if it would do.
			if strings.Contains(errs, tlscert.Fingerprint(impostor.cert)) {
				t.Errorf("%s: it shows the other fingerprint: %s", lang, errs)
			}
		}
	}
	if seen := impostor.requests(); len(seen) != 0 {
		t.Errorf("the impostor got %q", seen)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("files were made: %v", files)
	}
}

// newCertificate is one that Fipni makes for these names.
func newCertificate(t *testing.T, names ...string) *tlscert.Certificate {
	t.Helper()
	c, err := tlscert.Load(t.TempDir(), names, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The right certificate is still checked as always after that: one that is not for the name
// in the address is refused, and so is one that a program is given with --ca, or trusts by
// itself, for another server.
func TestConnectChecksTheCertificateAsAlways(t *testing.T) {
	other := newCertificate(t, "100.64.0.1") // not where it answers
	listener, err := tls.Listen("tcp", "127.0.0.1:0", other.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	stand := &standIn{key: auth.NewKey()}
	server := &http.Server{Handler: stand, ErrorLog: log.New(io.Discard, "", 0)}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	here := "https://" + listener.Addr().String()
	fipni, dir := newStandIn(t, true), t.TempDir()
	wrong := filepath.Join(dir, "wrong.pem")
	if err := os.WriteFile(wrong, tlscert.PEM(newStandInCertificate(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"another name":            {[]string{"--url", here, "--fingerprint", other.Fingerprint()}, "is not for that name or address"},
		"nothing to trust it by":  {[]string{"--url", fipni.url}, "does not trust the certificate"},
		"--ca of another program": {[]string{"--url", fipni.url, "--ca", wrong}, "does not trust the certificate"},
	} {
		input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
		code, _, errs := runConnect("en", input, append(c.args, "--save", filepath.Join(dir, "k.key"))...)
		if code != exitFailed || !strings.Contains(errs, c.want) || !strings.Contains(errs, "No code and no key was sent") && !strings.Contains(errs, "no code and no key was sent") || input.read {
			t.Errorf("%s: exit %d, asked %v: %s", name, code, input.read, errs)
		}
	}
	for _, r := range append(stand.requests(), fipni.requests()...) {
		if r != "GET /api/v1/agents" {
			t.Errorf("it sent %q", r)
		}
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("files were made: %v", files)
	}
}

// newStandInCertificate is a certificate that has nothing to do with any stand-in.
func newStandInCertificate(t *testing.T) *x509.Certificate {
	t.Helper()
	dir := t.TempDir()
	if _, err := tlscert.Load(dir, []string{"127.0.0.1"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(tlscert.File(dir))
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := tlscert.Read(data)
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

// --ca still works, with a copy of cert.pem that was brought there by hand, and the text
// names that copy in full.
func TestConnectWithACopiedCertificate(t *testing.T) {
	fipni, dir := newStandIn(t, true), t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("copy.pem", tlscert.PEM(fipni.cert), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runConnect("en", strings.NewReader(fakeCode+"\n"), "--url", fipni.url, "--save", "k.key", "--ca", "copy.pem", "--for", "grok")
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if code != exitOK || !strings.Contains(out, filepath.Join(here, "copy.pem")) || !strings.Contains(out, filepath.Join(here, "k.key")) {
		t.Errorf("exit %d: %s%s", code, out, errs)
	}
	if _, err := os.Stat("fipni-cert.pem"); err == nil {
		t.Error("a second copy was made")
	}
}

// Files that are there stay as they are: another certificate, and a file that is no key.
// Both are said before the code is asked for, or the code would be spent for nothing.
func TestConnectNeverWritesOverAFile(t *testing.T) {
	fipni := newStandIn(t, true)
	for name, c := range map[string]struct{ file, text, want string }{
		"another certificate": {"fipni-cert.pem", string(tlscert.PEM(newStandInCertificate(t))), "holds another certificate"},
		"no certificate":      {"fipni-cert.pem", "precious", "holds another certificate"},
		// A program that is given this file would trust the second one as well.
		"one more after it": {"fipni-cert.pem", string(tlscert.PEM(fipni.cert)) + string(tlscert.PEM(newStandInCertificate(t))), "holds another certificate, or more than this one"},
		"words before it":   {"fipni-cert.pem", "a note\n" + string(tlscert.PEM(fipni.cert)), "holds another certificate, or more than this one"},
		"not a key":         {"k.key", "precious", "holds something else than a Fipni key"},
		"an empty key file": {"k.key", "", "holds something else than a Fipni key"},
		"a long file":       {"k.key", fipni.key + strings.Repeat("\n", 70000), "holds something else than a Fipni key"},
	} {
		dir := t.TempDir()
		file := filepath.Join(dir, c.file)
		if err := os.WriteFile(file, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
		code, out, errs := runConnect("en", input, "--url", fipni.url, "--save", filepath.Join(dir, "k.key"), "--fingerprint", tlscert.Fingerprint(fipni.cert))
		if code != exitFailed || out != "" || !strings.Contains(errs, file+" "+c.want) || input.read {
			t.Errorf("%s: exit %d, asked %v: %s%s", name, code, input.read, out, errs)
		}
		if data, _ := os.ReadFile(file); string(data) != c.text {
			t.Errorf("%s: the file was changed", name)
		}
		if files, _ := os.ReadDir(dir); len(files) != 1 {
			t.Errorf("%s: files were made: %v", name, files)
		}
	}
	// A folder and a missing folder have join's words, and a link its own, wherever it leads:
	// also to a real key, or to the right certificate. The certificate's own name is refused in
	// any letters, as a Mac and Windows take them for the same.
	dir, linked := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{"real.key": fipni.key + "\n", "real.pem": string(tlscert.PEM(fipni.cert))} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	links := true
	for link, to := range map[string]string{filepath.Join(dir, "nowhere.key"): "nowhere", filepath.Join(dir, "link.key"): "real.key",
		filepath.Join(linked, "fipni-cert.pem"): "real.pem"} {
		if err := os.Symlink(filepath.Join(dir, to), link); err != nil || wine() {
			if runtime.GOOS != "windows" {
				t.Fatal(err)
			}
			links = false // without the right to make them
		}
	}
	for save, want := range map[string]string{dir: "is a folder", filepath.Join(dir, "no", "k.key"): "there is no folder",
		filepath.Join(dir, "nowhere.key"): "nowhere.key is a link", filepath.Join(dir, "link.key"): "link.key is a link",
		filepath.Join(linked, "k.key"): "fipni-cert.pem is a link", filepath.Join(dir, "Fipni-Cert.pem"): "is the name that Fipni's certificate gets"} {
		if strings.HasSuffix(want, "is a link") && !links {
			continue
		}
		input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
		if code, _, errs := runConnect("en", input, "--url", fipni.url, "--save", save, "--fingerprint", tlscert.Fingerprint(fipni.cert)); code != exitFailed || !strings.Contains(errs, want) || input.read {
			t.Errorf("%s: exit %d, asked %v: %s", save, code, input.read, errs)
		}
	}
	for _, r := range fipni.requests() {
		if strings.Contains(r, "join") || strings.Contains(r, "key") {
			t.Errorf("it sent %q", r)
		}
	}
}

// Whatever has the name of a new file, making it is refused as "exists" on every system, and
// what is there stays as it is. A link is not followed, so nothing is made where it leads.
// "join" and "connect" find the words for the person by that error.
func TestNewPrivateWhereSomethingIs(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	if err := errors.Join(os.WriteFile(at("file"), []byte("precious"), 0o600), os.Mkdir(at("folder"), 0o700)); err != nil {
		t.Fatal(err)
	}
	want := map[string]error{"file": fs.ErrExist, "folder": fs.ErrExist, filepath.Join("no", "file"): fs.ErrNotExist}
	for link, to := range map[string]string{"link": "nowhere", "link to a folder": "folder"} {
		if err := os.Symlink(at(to), at(link)); err == nil && !wine() { // Windows may refuse it, and Wine shows none
			want[link] = fs.ErrExist
		} else if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
	}
	for name, want := range want {
		if f, err := newPrivate(at(name)); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
			if err == nil {
				f.Close()
			}
		}
	}
	if data, _ := os.ReadFile(at("file")); string(data) != "precious" {
		t.Error("the file was changed")
	}
	if inside, err := os.ReadDir(at("folder")); err != nil || len(inside) != 0 {
		t.Errorf("the folder: %v, %v", inside, err)
	}
	if _, err := os.Lstat(at("nowhere")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the link was followed: %v", err)
	}
}

// A folder in the place of either file that "connect" makes gets Fipni's words, not the
// system's, and they say that the code is still good: one with the certificate's name, before
// the code is asked for, and one that takes the key's name while the code is typed.
func TestConnectWhereAFolderIs(t *testing.T) {
	fipni := newStandIn(t, true)
	for lang, words := range map[string]struct{ cert, certUnused string }{
		"en": {"holds another certificate, or more than this one", "An invite code has not been used"},
		"es": {"contiene otro certificado, o algo más que este", "Ningún código de invitación se ha gastado"},
	} {
		for _, name := range []string{certificateName, "k.key"} {
			dir := t.TempDir()
			save, folder := filepath.Join(dir, "k.key"), filepath.Join(dir, name)
			appear := func() {
				if err := os.Mkdir(folder, 0o700); err != nil {
					t.Error(err)
				}
			}
			input, want := &watchedInput{text: strings.NewReader(fakeCode + "\n")}, []string{folder + " " + words.cert, words.certUnused}
			if folder == save {
				input.onRead, want = appear, []string{folder + " " + joinWords[lang].folder, joinWords[lang].notUsed}
			} else {
				appear()
			}
			code, out, errs := runConnect(lang, input, "--url", fipni.url, "--save", save, "--fingerprint", tlscert.Fingerprint(fipni.cert))
			if code != exitFailed || out != "" || input.read != (folder == save) || !strings.Contains(errs, want[0]) || !strings.Contains(errs, want[1]) {
				t.Errorf("%s, %s: exit %d, asked %v: %s%s", lang, name, code, input.read, out, errs)
			}
			if inside, err := os.ReadDir(folder); err != nil || len(inside) != 0 {
				t.Errorf("%s, %s: the folder: %v, %v", lang, name, inside, err)
			}
		}
	}
	for _, r := range fipni.requests() {
		if strings.Contains(r, "join") || strings.Contains(r, "key") {
			t.Errorf("it sent %q", r)
		}
	}
}

// A file that is read is never read without end, and only an ordinary one is read at all.
func TestReadSmall(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	for size, fine := range map[int]bool{0: true, 64 << 10: true, 64<<10 + 1: false} {
		if err := os.WriteFile(file, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if data, small, err := readSmall(file); err != nil || small != fine || fine && len(data) != size {
			t.Errorf("%d bytes: small %v, %d read, %v", size, small, len(data), err)
		}
	}
	if _, small, err := readSmall(filepath.Dir(file)); err != nil || small {
		t.Errorf("a folder: %v, %v", small, err)
	}
	if _, _, err := readSmall(file + ".no"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("nothing there: %v", err)
	}
	// Another file has the name when this one is open, or a link that leads to it.
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.WriteFile(file+".other", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{file: true, file + ".other": false}
	if os.Symlink(file, file+".link") == nil && !wine() { // Windows may refuse it, and Wine shows none
		names[file+".link"] = false
	}
	for name, want := range names {
		if got, err := hasName(f, name); err != nil || got != want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// What is wrong with the key, or with one of the two doors, is said with Fipni's own
// reason, and no text to paste is printed for something that would not work.
func TestConnectSaysWhatIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*standIn)
		want   []string
	}{
		"an old key": {func(s *standIn) { s.key = auth.NewKey() }, []string{"does not take the key in", "wrong or revoked", "of another Fipni, leave it there", "fipni invite"}},
		"stopped":    {func(s *standIn) { s.refuses["/api/v1/agents"] = 503 }, []string{"refuses it now (status 503)", "Not allowed."}},
		"no MCP":     {func(s *standIn) { s.refuses["/mcp"] = 403 }, []string{"works for REST", "MCP is refused there (status 403)", "put the proxy in trusted_proxies"}},
		"not Fipni":  {func(s *standIn) { s.plain = true }, []string{"it is not Fipni", "No code and no key was sent"}},
		"odd":        {func(s *standIn) { s.odd = true }, []string{"does not answer it as Fipni does", "It got the key", "fipni revoke"}},
	} {
		fipni, save := newStandIn(t, false), filepath.Join(t.TempDir(), "k.key")
		if err := os.WriteFile(save, []byte(fipni.key+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		c.change(fipni)
		code, out, errs := runConnect("en", strings.NewReader(""), "--url", fipni.url, "--save", save, "--for", "claude")
		if code != exitFailed || out != "" {
			t.Errorf("%s: exit %d: %s%s", name, code, out, errs)
		}
		for _, want := range c.want {
			if !strings.Contains(errs, want) {
				t.Errorf("%s: %q is not in: %s", name, want, errs)
			}
		}
		if strings.Contains(errs, "\x1b") {
			t.Errorf("%s: a control code reaches the terminal: %q", name, errs)
		}
		if name == "not Fipni" && slices.ContainsFunc(fipni.requests(), func(r string) bool { return strings.HasSuffix(r, " key") }) {
			t.Error("the key went to a program that is not Fipni")
		}
	}
}

// Something else that refuses in a similar form is not taken for Fipni: it gets no code and no
// key. Fipni refuses a request without a key in one way only.
func TestConnectKnowsFipniByItsRefusal(t *testing.T) {
	for name, answer := range map[string]func(http.ResponseWriter){
		"another code":      saying(401, `{"error":{"code":"invalid_api_key","message":"You did not provide an API key."}}`),
		"another status":    saying(403, `{"error":{"code":"unauthorized","message":"No."}}`),
		"no refusal at all": saying(200, `{"error":{"code":"unauthorized","message":"No."}}`),
		"a page":            saying(401, `<html>Log in</html>`),
	} {
		fipni, dir := newStandIn(t, false), t.TempDir()
		fipni.instead = map[string]func(http.ResponseWriter){"GET /api/v1/agents": answer}
		there := filepath.Join(dir, "there.key")
		if err := os.WriteFile(there, []byte(fipni.key+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, save := range []string{there, filepath.Join(dir, "new.key")} {
			input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
			code, out, errs := runConnect("en", input, "--url", fipni.url, "--save", save)
			if code != exitFailed || out != "" || input.read || !strings.Contains(errs, "it is not Fipni") {
				t.Errorf("%s: exit %d, asked %v: %s%s", name, code, input.read, out, errs)
			}
		}
		if seen := fipni.requests(); !slices.Equal(seen, []string{"GET /api/v1/agents", "GET /api/v1/agents"}) {
			t.Errorf("%s: it sent %q", name, seen)
		}
	}
}

// "It works for MCP" is said only when Fipni's MCP has answered. A proxy may show a page of its
// own there, with status 200, or lead to another program's MCP.
func TestConnectWantsFipnisMCP(t *testing.T) {
	for name, text := range map[string]string{
		"a page":            "<html>Welcome</html>",
		"an error":          `{"jsonrpc":"2.0","id":1,"error":{"code":-32600,"message":"no"}}`,
		"nothing in it":     `{"jsonrpc":"2.0","id":1,"result":{}}`,
		"another program's": strings.Replace(mcpReply, `"name":"fipni"`, `"name":"weather"`, 1),
		"another version":   strings.Replace(mcpReply, `"jsonrpc":"2.0"`, `"jsonrpc":"1.0"`, 1),
		"another question":  strings.Replace(mcpReply, `"id":1`, `"id":2`, 1),
		"no version":        strings.Replace(mcpReply, `"2025-06-18"`, `""`, 1),
	} {
		fipni, save := newStandIn(t, false), filepath.Join(t.TempDir(), "k.key")
		fipni.instead = map[string]func(http.ResponseWriter){"POST /mcp key": saying(200, text)}
		for lang, want := range map[string]string{"en": "what answers there at /mcp is not Fipni", "es": "lo que responde allí en /mcp no es Fipni"} {
			code, out, errs := runConnect(lang, strings.NewReader(fakeCode+"\n"), "--url", fipni.url, "--save", save, "--for", "claude")
			if code != exitFailed || strings.Contains(out, "claude mcp") || !strings.Contains(errs, want) || !strings.Contains(errs, save) {
				t.Errorf("%s, %s: exit %d: %s%s", name, lang, code, out, errs)
			}
		}
	}
	for _, name := range []string{"fipni", "fifi"} { // also a Fipni from before it got this name
		if !isMCP([]byte(strings.Replace(mcpReply, `"name":"fipni"`, `"name":"`+name+`"`, 1))) {
			t.Errorf("%s is not taken for Fipni", name)
		}
	}
}

// What answers can put anything in its words. None of it may reach the terminal as a control
// code, and the code and the key are not shown when they come back.
func TestTheirWordsAreShownSafely(t *testing.T) {
	const evil = `\u001b[2J`
	for name, c := range map[string]struct {
		request, want string
		answer        func(key string) func(http.ResponseWriter)
		had           bool // the key is there already
	}{
		"a refused code": {"POST /api/v1/join", "joining was refused (status 403): no *** here", func(string) func(http.ResponseWriter) {
			return saying(403, `{"error":{"code":"x","message":"no `+fakeCode+` here`+evil+`"}}`)
		}, false},
		"a name with a control code": {"POST /api/v1/join", "took the invite code, but does not answer as Fipni does", func(key string) func(http.ResponseWriter) {
			return saying(201, `{"agent":"bot`+evil+`","key":"`+key+`"}`)
		}, false},
		"no key in it": {"POST /api/v1/join", "took the invite code, but does not answer as Fipni does", func(string) func(http.ResponseWriter) {
			return saying(201, `{"agent":"bot","key":"none"}`)
		}, false},
		"a refused key": {"GET /api/v1/agents key", "It says: bad: ***", func(key string) func(http.ResponseWriter) {
			return saying(401, `{"error":{"code":"unauthorized","message":"bad: `+key+evil+`"}}`)
		}, true},
		"REST refused": {"GET /api/v1/agents key", "(status 500): Bearer ***", func(key string) func(http.ResponseWriter) {
			return saying(500, `{"error":{"code":"x","message":"Bearer `+key+`","detail":"`+evil+`"}}`)
		}, true},
		"MCP refused": {"POST /mcp key", "(status 502): *** ***", func(key string) func(http.ResponseWriter) {
			return saying(502, `{"error":{"code":"x","message":"`+key+`","detail":"`+key+evil+`"}}`)
		}, true},
		"another name for the key": {"GET /api/v1/agents key", "does not answer it as Fipni does", func(key string) func(http.ResponseWriter) {
			return saying(200, `{"you":"`+key+`"}`)
		}, true},
	} {
		fipni, save := newStandIn(t, false), filepath.Join(t.TempDir(), "k.key")
		fipni.instead = map[string]func(http.ResponseWriter){c.request: c.answer(fipni.key)}
		if c.had {
			if err := os.WriteFile(save, []byte(fipni.key+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		runs := []func() (int, string, string){func() (int, string, string) {
			return runConnect("en", strings.NewReader(fakeCode+"\n"), "--url", fipni.url, "--save", save)
		}}
		if !c.had {
			runs = append(runs, func() (int, string, string) {
				return runJoin("en", strings.NewReader(fakeCode+"\n"), "--url", fipni.url, "--save", save)
			})
		}
		for _, run := range runs {
			code, out, errs := run()
			if all := out + errs; code != exitFailed || !strings.Contains(errs, c.want) || strings.Contains(all, "\x1b") ||
				strings.Contains(all, fipni.key) || strings.Contains(all, fakeCode) {
				t.Errorf("%s: exit %d: %q %q", name, code, out, errs)
			}
			if _, err := os.Stat(save); err == nil && !c.had {
				t.Errorf("%s: a key file was left behind", name)
			}
		}
	}
}

// "connect" has a connection open when it sends the code: it has just asked who answers. When
// the answer to the code then does not come, or breaks off, the code may have been used, and
// nobody may be told that it was not. It is said what to do instead.
func TestConnectWhenTheCodeGetsNoAnswer(t *testing.T) {
	shortJoinWait(t)
	release := make(chan struct{})
	defer close(release)
	for name, answer := range map[string]func(http.ResponseWriter){
		"no answer": func(http.ResponseWriter) {
			select {
			case <-release:
			case <-time.After(10 * time.Second):
			}
		},
		"half an answer": func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(201)
			io.WriteString(w, `{"agent":"tester","ke`)
		},
	} {
		for _, encrypted := range []bool{false, true} {
			fipni := newStandIn(t, encrypted)
			fipni.instead = map[string]func(http.ResponseWriter){"POST /api/v1/join": answer}
			for lang, want := range map[string]string{"en": "The invite code may have been used", "es": "Puede que el código de invitación ya se haya gastado"} {
				save := filepath.Join(t.TempDir(), "k.key")
				args := []string{"--url", fipni.url, "--save", save}
				if encrypted {
					args = append(args, "--fingerprint", tlscert.Fingerprint(fipni.cert))
				}
				code, _, errs := runConnect(lang, strings.NewReader(fakeCode+"\n"), args...)
				if code != exitFailed || !strings.Contains(errs, want) || !strings.Contains(errs, "--replace") ||
					strings.Contains(errs, joinWords[lang].notUsed) || strings.Contains(errs, noAnswer[lang]) {
					t.Errorf("%s, encrypted %v, %s: exit %d: %s", name, encrypted, lang, code, errs)
				}
				if _, err := os.Lstat(save); err == nil {
					t.Errorf("%s, %s: a key file was left behind", name, lang)
				}
			}
		}
	}
	// A certificate that is refused ends it before that: the code never left this computer.
	fipni, dir := newStandIn(t, true), t.TempDir()
	other := filepath.Join(dir, "other.crt")
	if err := os.WriteFile(other, tlscert.PEM(newStandInCertificate(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runJoin("en", strings.NewReader(fakeCode+"\n"), "--url", fipni.url, "--ca", other, "--save", filepath.Join(dir, "k.key"))
	if code != exitFailed || !strings.Contains(errs, "certificate") || strings.Contains(errs, "may have been used") || len(fipni.requests()) != 0 {
		t.Errorf("another certificate: exit %d: %s", code, errs)
	}
}

// Whoever reads that something else answers has to know whether their code and key are still
// theirs. Each message of what ends before anything is sent says so, in both languages, and
// the one after it says the opposite.
func TestConnectSaysWhetherAnythingWasSent(t *testing.T) {
	for lang, want := range map[string]string{"en": "no code and no key was sent", "es": "no se ha enviado ningún código ni ninguna clave"} {
		text := i18n.New(lang)
		for _, key := range []string{"err_connect_other_cert", "err_connect_cert_name", "err_connect_unknown_cert", "err_connect_no_answer", "err_connect_not_fipni"} {
			if said := strings.ToLower(text.T(key)); !strings.Contains(said, want) {
				t.Errorf("%s: %s does not say it: %s", lang, key, said)
			}
		}
		if said := strings.ToLower(text.T("err_connect_odd_reply")); strings.Contains(said, want) {
			t.Errorf("%s: it says that nothing was sent: %s", lang, said)
		}
	}
}

// Wrong options end it before anything is asked or sent.
func TestConnectOptions(t *testing.T) {
	fipni, dir := newStandIn(t, false), t.TempDir()
	save := filepath.Join(dir, "k.key")
	for name, c := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no address":        {[]string{"--save", save}, exitUsage, "Usage:"},
		"no file":           {[]string{"--url", fipni.url}, exitUsage, "Usage:"},
		"a word too many":   {[]string{"--url", fipni.url, "--save", save, "x"}, exitUsage, "Usage:"},
		"both kinds":        {[]string{"--url", "https://127.0.0.1:1", "--save", save, "--ca", "x", "--fingerprint", "y"}, exitUsage, "Usage:"},
		"no fingerprint":    {[]string{"--url", "https://127.0.0.1:1", "--save", save, "--fingerprint="}, exitFailed, `"" is not a whole fingerprint`},
		"plain, none":       {[]string{"--url", fipni.url, "--save", save, "--fingerprint", ""}, exitFailed, "has no certificate"},
		"no name for --ca":  {[]string{"--url", "https://127.0.0.1:1", "--save", save, "--ca="}, exitUsage, "--fingerprint CODE | --ca CERTFILE"},
		"both, one empty":   {[]string{"--url", "https://127.0.0.1:1", "--save", save, "--ca", "x", "--fingerprint="}, exitUsage, "Usage:"},
		"another program":   {[]string{"--url", fipni.url, "--save", save, "--for", "Claude"}, exitFailed, "claude, codex, grok, opencode"},
		"plain elsewhere":   {[]string{"--url", "http://192.168.1.2:8765", "--save", save}, exitFailed, "https://"},
		"plain with a code": {[]string{"--url", fipni.url, "--save", save, "--fingerprint", strings.Repeat("a", 64)}, exitFailed, "has no certificate"},
		"plain with --ca":   {[]string{"--url", fipni.url, "--save", save, "--ca", "x"}, exitFailed, "has no certificate"},
		"a short code":      {[]string{"--url", "https://127.0.0.1:1", "--save", save, "--fingerprint", strings.Repeat("a", 62)}, exitFailed, "not a whole fingerprint"},
		"no certificate":    {[]string{"--url", "https://127.0.0.1:1", "--save", save, "--ca", filepath.Join("..", "cli", "connect.go")}, exitFailed, "does not hold a certificate"},
		"nobody is there":   {[]string{"--url", closedAddress(t), "--save", save}, exitFailed, "nothing answered at"},
	} {
		input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
		code, _, errs := runConnect("en", input, c.args...)
		if code != c.code || !strings.Contains(errs, c.want) || input.read {
			t.Errorf("%s: exit %d, asked %v: %s", name, code, input.read, errs)
		}
	}
	if len(fipni.requests()) != 0 {
		t.Errorf("requests: %q", fipni.requests())
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("files were made: %v", files)
	}
}

// closedAddress is one of this computer's where nobody listens.
func closedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return "http://" + listener.Addr().String()
}

func TestFullPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{"~/a.key": filepath.Join(home, "a.key"), "b.key": filepath.Join(here, "b.key"),
		"~x": filepath.Join(here, "~x"), "~": filepath.Join(here, "~"), filepath.Join(home, "c"): filepath.Join(home, "c")}
	if runtime.GOOS == "windows" {
		cases[`~\a.key`] = filepath.Join(home, "a.key")
	}
	for name, want := range cases {
		if got, err := fullPath(name); err != nil || got != want {
			t.Errorf("%s: %s, %v, want %s", name, got, err, want)
		}
	}
}
