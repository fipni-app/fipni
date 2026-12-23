package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/tlscert"
)

// certificateName is the file in which "connect" keeps Fipni's certificate, next to
// the key: the name that the guides use for it.
const certificateName = "fipni-cert.pem"

// connection is what an agent's program needs to use Fipni.
type connection struct {
	address string // such as https://name:8766
	key     string // the file with the key, in full
	cert    string // the file with the certificate to trust, in full; empty when none is needed
}

// connect is "fipni connect": one command on the agent's computer, from an invite to a
// program that uses Fipni. It trades the code for a key, as "join" does, tries the key at
// both doors, and prints what to give to the agent's program.
//
// It changes no other program's settings (the maintainer's choice, 2026-12-22): it writes
// the key and, with --fingerprint, the certificate, and prints the rest. The key itself is
// never printed, nor put in a text that is to be pasted.
func (e env) connect(ctx context.Context, args []string) int {
	var address, save, program string
	// Given with nothing in it, as when a variable is empty, neither of these may count as not
	// given: then any certificate that this computer trusts would do.
	var caFile, fingerprint typed
	flags := flag.NewFlagSet("connect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&address, "url", "", "")
	flags.Var(&caFile, "ca", "")
	flags.Var(&fingerprint, "fingerprint", "")
	flags.StringVar(&save, "save", "", "")
	flags.StringVar(&program, "for", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || address == "" || save == "" || caFile.empty() || caFile.given && fingerprint.given {
		fmt.Fprintln(e.stderr, e.text.T("usage"))
		return exitUsage
	}

	// Everything that can be wrong is said before the code is asked for.
	if program != "" && !slices.Contains(programs, program) {
		return e.failed(i18n.Err("err_connect_program", program, strings.Join(programs, ", ")))
	}
	u, err := safeURL(address)
	if err != nil {
		return e.failed(err)
	}
	if u.Scheme == "http" && (caFile.given || fingerprint.given) {
		return e.failed(i18n.Err("err_connect_plain"))
	}
	at := connection{address: u.Scheme + "://" + u.Host}
	if at.key, err = fullPath(save); err != nil {
		return e.failed(err)
	}
	// The certificate gets this name in the same folder, and would be in the key's way when
	// the code has been asked for. To a Mac and to Windows, capital letters are the same name.
	if fingerprint.given && strings.EqualFold(filepath.Base(at.key), certificateName) {
		return e.failed(i18n.Err("err_connect_save_cert", at.key))
	}
	key, err := savedKey(at.key)
	if err != nil {
		return e.failed(err)
	}
	if key == "" {
		if err := checkSave("connect", at.key); err != nil {
			return e.failed(err)
		}
	}
	var client *http.Client
	if client, at.cert, err = trust(ctx, at, caFile, fingerprint); err != nil {
		return e.failed(err)
	}

	had := key != ""
	if !had {
		var agent string
		if agent, key, err = e.trade(ctx, client, at.address, "connect", at.key); err != nil {
			return e.failed(err)
		}
		e.say("joined", agent, at.key)
	}
	agent, err := tryKey(ctx, client, at, key)
	if err != nil {
		return e.failed(err)
	}
	if had {
		e.say("connect_had_key", at.key, agent)
	}
	if at.cert != "" {
		e.say("connect_cert", at.cert)
	}
	e.say("connect_works", at.address)
	e.warnOpen(at.key)
	fmt.Fprintln(e.stdout)
	e.sayPaste(program, at, thisShell)
	return exitOK
}

// fullPath is a file's name with its folder, as the printed texts need it. A "~" that
// the shell left alone, as Windows' does, is the person's home folder.
func fullPath(name string) (string, error) {
	if len(name) > 1 && name[0] == '~' && os.IsPathSeparator(name[1]) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		name = filepath.Join(home, name[2:])
	}
	return filepath.Abs(name)
}

// readSmall reads a file that is there already, or says small is false when it is no
// ordinary small file: a folder, or something that could go on without end.
//
// A link is refused, wherever it leads: whoever can write to the folder may have put it there.
func readSmall(name string) (data []byte, small bool, err error) {
	there, err := os.Lstat(name)
	if err != nil {
		return nil, false, err
	}
	if there.Mode()&fs.ModeSymlink != 0 {
		return nil, false, i18n.Err("err_connect_link", name)
	}
	if !there.Mode().IsRegular() {
		return nil, false, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	// Something else may have got the name since the look.
	if same, err := hasName(f, name); err != nil || !same {
		return nil, false, err
	}
	const most = 64 << 10 // far more than a key or a certificate needs
	data, err = io.ReadAll(io.LimitReader(f, most+1))
	return data, len(data) <= most, err
}

// hasName says whether an open file is the one with this name, and not what a link of that
// name leads to. The name is looked at after the opening: on Windows, Go finds out which file
// an earlier look was about only when the two are compared, and by the name.
func hasName(f *os.File, name string) (bool, error) {
	opened, err := f.Stat()
	if err != nil {
		return false, err
	}
	there, err := os.Lstat(name)
	return err == nil && os.SameFile(there, opened), err
}

// savedKey is the key in the file save, or nothing when there is no such file. A file
// that holds something else is an error, and stays as it is.
//
// So is one with a space around the key, or the end of a line as Windows writes it. What is
// pasted, here and in docs/rest-guide.md, gives a program the file's text as the shell reads
// it, and that would go along with the key. Fipni itself ends the line with "\n".
func savedKey(save string) (string, error) {
	info, err := os.Lstat(save)
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir() {
		return "", nil // checkSave has the words for a folder
	}
	data, small, err := readSmall(save)
	if err != nil {
		return "", err
	}
	if !small {
		return "", i18n.Err("err_connect_not_a_key", save)
	}
	key := strings.TrimSpace(string(data))
	if !auth.LooksLikeKey(key) {
		return "", i18n.Err("err_connect_not_a_key", save)
	}
	if text := string(data); text != key && text != key+"\n" {
		return "", i18n.Err("err_connect_key_and_more", save, thisShell.keyAlone(save))
	}
	return key, nil
}

// errOtherCertificate is why a connection ends whose certificate is not the one that the
// person's command names.
var errOtherCertificate = i18n.Err("err_connect_other_cert")

// trust finds out whether Fipni answers at the address, and is the one that the person
// means, before any code or key is sent there. It returns the client for everything after
// it, and the file with the certificate that other programs need too.
//
// With a fingerprint, the certificate comes from the address itself. That is safe because
// the fingerprint came from the person, by the same way as the invite code: no other
// certificate has it, and nobody without Fipni's own private key can use this one.
func trust(ctx context.Context, at connection, caFile, fingerprint typed) (client *http.Client, cert string, err error) {
	switch {
	case caFile.given:
		if cert, err = fullPath(caFile.text); err != nil {
			return nil, "", err
		}
		pool, err := poolFrom(cert)
		if err != nil {
			return nil, "", err
		}
		client = caller(pool)
		return client, cert, answers(ctx, client, at.address)
	case !fingerprint.given:
		client = caller(nil)
		return client, "", answers(ctx, client, at.address)
	}

	want, ok := tlscert.ParseFingerprint(fingerprint.text)
	if !ok {
		return nil, "", i18n.Err("err_connect_fingerprint", fingerprint.text)
	}
	var found *x509.Certificate
	first := caller(x509.NewCertPool())
	config := first.Transport.(*http.Transport).TLSClientConfig
	// Go's own check is off for this one connection, because it needs the certificate
	// that is being fetched. The fingerprint is the check here, and a stricter one.
	config.InsecureSkipVerify = true
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if tlscert.Fingerprint(state.PeerCertificates[0]) != want {
			return errOtherCertificate
		}
		found = state.PeerCertificates[0]
		return nil
	}
	err = answers(ctx, first, at.address)
	first.CloseIdleConnections()
	if err != nil {
		return nil, "", err
	}
	// From here on Go checks as always, with this certificate: also the name and the dates.
	pool := x509.NewCertPool()
	pool.AddCert(found)
	client = caller(pool)
	if err := answers(ctx, client, at.address); err != nil {
		return nil, "", err
	}
	cert = filepath.Join(filepath.Dir(at.key), certificateName)
	return client, cert, keepCertificate(cert, found)
}

// keepCertificate saves the certificate in a new file. The same one may be there already;
// another one stays, as some program may trust the Fipni that it belongs to.
//
// A file that is there must be the same byte for byte. A program trusts every certificate
// that it finds in the file, and it may find more there than Go does.
func keepCertificate(file string, certificate *x509.Certificate) error {
	text := tlscert.PEM(certificate)
	f, err := newPrivate(file) // not secret, but nobody else may change what a program trusts
	if errors.Is(err, fs.ErrExist) {
		data, small, err := readSmall(file)
		if err == nil && (!small || !bytes.Equal(data, text)) {
			return i18n.Err("err_connect_other_file", file)
		}
		return err
	}
	if err != nil {
		return err
	}
	_, err = f.Write(text)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(file)
	}
	return err
}

// ask sends one request to Fipni and returns the answer's status and text. With no key it
// sends none.
func ask(ctx context.Context, client *http.Client, method, url, key, body string) (status int, text []byte, err error) {
	request, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	reply, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer reply.Body.Close()
	text, err = io.ReadAll(io.LimitReader(reply.Body, 1<<20))
	return reply.StatusCode, text, err
}

// theirWords is a text from whatever answers at the address, as it can be shown: with nothing in
// it that the terminal would obey, and without the code or the key that was sent there, which
// some programs repeat when they refuse a request.
func theirWords(text string, sent ...string) string {
	for _, secret := range sent {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	return visible(text)
}

// refusal is what Fipni says when it refuses a request that brought this key: a code for
// programs, and words for people. Both are empty when the text is not Fipni's.
func refusal(text []byte, key string) (code, words string) {
	var out struct {
		Error struct{ Code, Message, Detail string }
	}
	if json.Unmarshal(text, &out) != nil || out.Error.Code == "" {
		return "", ""
	}
	return out.Error.Code, theirWords(strings.TrimSpace(out.Error.Message+" "+out.Error.Detail), key)
}

// answers says whether Fipni answers at this address, asked without a key. Then Fipni always
// refuses, in one way: internal/server looks at the key before anything else. Many other
// programs refuse in a similar form, but with another status or code.
func answers(ctx context.Context, client *http.Client, address string) error {
	status, text, err := ask(ctx, client, http.MethodGet, address+"/api/v1/agents", "", "")
	code, _ := refusal(text, "")
	var unknown *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errOtherCertificate):
		return errOtherCertificate
	case errors.As(err, new(x509.HostnameError)):
		return i18n.Err("err_connect_cert_name", address)
	case errors.As(err, &unknown):
		return i18n.Err("err_connect_unknown_cert", address, unknown.Err)
	case neverConnected(err, false):
		return i18n.Err("err_connect_no_answer", address)
	case err != nil:
		return err
	case status != http.StatusUnauthorized || code != "unauthorized":
		return i18n.Err("err_connect_not_fipni", address, status)
	}
	return nil
}

// tryKey tries the key at both doors and returns the agent's name. The second one is MCP,
// which can be refused where REST works, as behind a reverse proxy that Fipni does not
// know. Few programs show why, so it is said here.
func tryKey(ctx context.Context, client *http.Client, at connection, key string) (agent string, err error) {
	status, text, err := ask(ctx, client, http.MethodGet, at.address+"/api/v1/agents", key, "")
	if err != nil {
		return "", err
	}
	var out struct{ You string }
	_, words := refusal(text, key)
	switch {
	case status == http.StatusUnauthorized:
		return "", i18n.Err("err_connect_old_key", at.key, words)
	case status != http.StatusOK:
		return "", i18n.Err("err_connect_refused", at.key, status, words)
	case json.Unmarshal(text, &out) != nil || !store.ValidAgentName(out.You):
		return "", i18n.Err("err_connect_odd_reply", at.key, at.address)
	}
	status, text, err = ask(ctx, client, http.MethodPost, at.address+"/mcp", key,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},`+
			`"clientInfo":{"name":"fipni-connect","version":"1"}}}`)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		_, words = refusal(text, key)
		return "", i18n.Err("err_connect_no_mcp", at.key, at.address, status, words)
	}
	if !isMCP(text) {
		return "", i18n.Err("err_connect_odd_mcp", at.key, at.address)
	}
	return out.You, nil
}

// isMCP says whether this is how Fipni's MCP answers "initialize". Status 200 alone is not
// enough: a proxy that knows only Fipni's other addresses may show a page of its own at /mcp.
func isMCP(text []byte) bool {
	var out struct {
		JSONRPC string
		ID      int
		Result  struct {
			ProtocolVersion string
			ServerInfo      struct{ Name string }
		}
	}
	return json.Unmarshal(text, &out) == nil && out.JSONRPC == "2.0" && out.ID == 1 && out.Result.ProtocolVersion != "" &&
		(out.Result.ServerInfo.Name == "fipni" || out.Result.ServerInfo.Name == "fifi") // its name before, as in auth.oldKeyPrefix
}
