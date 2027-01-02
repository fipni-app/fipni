package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/tlscert"
)

// fakeCode has the form of an invite code, and is not one.
var fakeCode = "fipni_invite_" + strings.Repeat("0", 40)

// watchedInput is standard input that says whether it was read, and can do
// something the first time it is: make a file appear between fipni join's
// check and the moment it makes the key file.
type watchedInput struct {
	read   bool
	onRead func()
	text   io.Reader
}

func (w *watchedInput) Read(p []byte) (int, error) {
	if !w.read && w.onRead != nil {
		w.onRead()
	}
	w.read = true
	return w.text.Read(p)
}

// fakeFipni answers every join with a new key, and counts the requests.
func fakeFipni(t *testing.T) (url string, requests *atomic.Int32) {
	t.Helper()
	requests = new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{"agent": "tester", "key": auth.NewKey()})
	}))
	t.Cleanup(server.Close)
	return server.URL, requests
}

// runJoin runs "fipni join ARGS" in a language, with input as what is typed.
func runJoin(lang string, input io.Reader, args ...string) (code int, stdout, stderr string) {
	getenv := func(key string) string {
		if key == "FIPNI_LANG" {
			return lang
		}
		return ""
	}
	var out, errs bytes.Buffer
	code = Run(context.Background(), append([]string{"join"}, args...), getenv, input, &out, &errs)
	return code, out.String(), errs.String()
}

var joinWords = map[string]struct{ exists, folder, example, noFolder, notUsed string }{
	"en": {"already exists, and fipni join never writes over a file", "is a folder", "NAME.key", "there is no folder",
		"Your invite code has not been used: keep it for the next try."},
	"es": {"ya existe, y fipni join nunca escribe encima de un archivo", "es una carpeta", "NOMBRE.key", "no existe la carpeta",
		"Tu código de invitación no se ha gastado: guárdalo para el próximo intento."},
}

// A --save that is in the way is refused before the code is asked for, so a
// person never pastes a code for nothing: standard input is left unread and
// no request reaches Fipni. Then the same code joins. M15 step 4.
func TestJoinChecksSaveBeforeTheCode(t *testing.T) {
	for lang, words := range joinWords {
		dir := t.TempDir()
		url, requests := fakeFipni(t)
		file := filepath.Join(dir, "old.key")
		if err := os.WriteFile(file, []byte("precious"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link.key")
		if err := os.Symlink(filepath.Join(dir, "nowhere"), link); err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(dir, "keys")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, tc := range map[string]struct{ save, want, also string }{
			"a file":           {file, file + " " + words.exists, ""},
			"a link":           {link, link + " " + words.exists, ""},
			"a folder":         {folder, folder + " " + words.folder, folder + string(filepath.Separator) + words.example},
			"a missing folder": {filepath.Join(dir, "nofolder", "k.key"), words.noFolder + " " + filepath.Join(dir, "nofolder"), ""},
		} {
			input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
			code, out, errs := runJoin(lang, input, "--url", url, "--save", tc.save)
			if code != exitFailed || out != "" || !strings.Contains(errs, tc.want) || !strings.Contains(errs, tc.also) ||
				!strings.Contains(errs, words.notUsed) {
				t.Errorf("%s, %s: exit %d, stdout %q, stderr %q", lang, name, code, out, errs)
			}
			if input.read || requests.Load() != 0 {
				t.Errorf("%s, %s: the code was asked for (read %v) or sent (%d requests)", lang, name, input.read, requests.Load())
			}
		}
		if data, _ := os.ReadFile(file); string(data) != "precious" {
			t.Errorf("%s: the old key file was changed", lang)
		}
		if _, err := os.Lstat(filepath.Join(dir, "nowhere")); err == nil {
			t.Errorf("%s: the link was followed", lang)
		}
		if entries, _ := os.ReadDir(folder); len(entries) != 0 {
			t.Errorf("%s: something was made in the folder: %v", lang, entries)
		}
		if _, err := os.Stat(filepath.Join(dir, "nofolder")); err == nil {
			t.Errorf("%s: the missing folder was made", lang)
		}

		// The same code, with a --save that is free, joins.
		fresh := filepath.Join(folder, "new.key")
		code, _, errs := runJoin(lang, strings.NewReader(fakeCode+"\n"), "--url", url, "--save", fresh)
		info, err := os.Stat(fresh)
		if code != exitOK || err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 || requests.Load() != 1 {
			t.Errorf("%s: a normal join: exit %d, %v, %d requests, %s", lang, code, err, requests.Load(), errs)
		}
	}
}

// When the file, a folder, or the lack of a folder appears after the check,
// while the person is pasting the code, making the file is still refused, with
// the same words, and the code is not sent. M15 step 4.
func TestJoinSaveThatChangesWhileTheCodeIsTyped(t *testing.T) {
	for lang, words := range joinWords {
		dir := t.TempDir()
		url, requests := fakeFipni(t)
		save := filepath.Join(dir, "sub", "k.key")
		for name, tc := range map[string]struct {
			change func() error
			want   string
		}{
			"a file appears":   {func() error { return os.WriteFile(save, []byte("precious"), 0o600) }, save + " " + words.exists},
			"a folder appears": {func() error { return os.Mkdir(save, 0o700) }, save + " " + words.folder},
			"the folder goes":  {func() error { return os.Remove(filepath.Dir(save)) }, words.noFolder + " " + filepath.Dir(save)},
		} {
			os.RemoveAll(filepath.Dir(save))
			if err := os.Mkdir(filepath.Dir(save), 0o700); err != nil {
				t.Fatal(err)
			}
			input := &watchedInput{text: strings.NewReader(fakeCode + "\n"), onRead: func() {
				if err := tc.change(); err != nil {
					t.Error(err)
				}
			}}
			code, _, errs := runJoin(lang, input, "--url", url, "--save", save)
			if code != exitFailed || !input.read || !strings.Contains(errs, tc.want) || !strings.Contains(errs, words.notUsed) {
				t.Errorf("%s, %s: exit %d, read %v, stderr %q", lang, name, code, input.read, errs)
			}
			if requests.Load() != 0 {
				t.Errorf("%s, %s: the code was sent", lang, name)
			}
			if data, err := os.ReadFile(save); err == nil && string(data) != "precious" {
				t.Errorf("%s, %s: the file that appeared was changed", lang, name)
			}
		}
	}
}

// A folder at --save fails the open as "exists", or as "is a directory" where
// the system's own words come through: both get the folder words, not the
// operating system's. This runs on every system.
func TestJoinSaveFolderOnEverySystem(t *testing.T) {
	save := filepath.Join(t.TempDir(), "k.key")
	if err := os.Mkdir(save, 0o700); err != nil {
		t.Fatal(err)
	}
	want := saveProblem("join", save, fs.ErrExist).Error()
	if !strings.Contains(want, joinWords["en"].folder) {
		t.Fatalf("the folder words are not %q: %q", joinWords["en"].folder, want)
	}
	for name, err := range map[string]error{
		"exists":         &fs.PathError{Op: "open", Path: save, Err: syscall.EEXIST},
		"is a directory": &fs.PathError{Op: "open", Path: save, Err: syscall.EISDIR},
	} {
		if got := saveProblem("join", save, err).Error(); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

var noAnswer = map[string]string{"en": "nothing answered at", "es": "nada respondió en"}

// connectDoc is where the words point, in each language's docs.
var connectDoc = map[string]string{"en": "(docs/connect.md)", "es": "(docs/es/connect.md)"}

// A port where nothing listens: no connection was made, so the code surely
// never left this computer, and the words say so. M15 step 5.
func TestJoinWhenFipniDoesNotAnswer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + listener.Addr().String()
	listener.Close()
	for lang, words := range joinWords {
		save := filepath.Join(t.TempDir(), "k.key")
		code, _, errs := runJoin(lang, strings.NewReader(fakeCode+"\n"), "--url", url, "--save", save)
		if code != exitFailed || !strings.Contains(errs, noAnswer[lang]+" "+url+". ") || !strings.Contains(errs, connectDoc[lang]) ||
			!strings.Contains(errs, words.notUsed) {
			t.Errorf("%s: exit %d, stderr %q", lang, code, errs)
		}
		if _, err := os.Lstat(save); err == nil {
			t.Errorf("%s: a key file was left behind", lang)
		}
	}
}

// A Fipni that takes the code and then breaks the connection, closing it or
// cutting it off: the code may have been used, so the words must not say it
// was not, nor that nothing answered. M15 step 5.
func TestJoinWhenTheReplyBreaks(t *testing.T) {
	for name, cut := range map[string]bool{"closed": false, "cut off": true} {
		requests := new(atomic.Int32)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			io.ReadAll(r.Body)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			if cut {
				conn.(*net.TCPConn).SetLinger(0)
			}
			conn.Close()
		}))
		for lang, words := range joinWords {
			save := filepath.Join(t.TempDir(), "k.key")
			code, _, errs := runJoin(lang, strings.NewReader(fakeCode+"\n"), "--url", server.URL, "--save", save)
			if code != exitFailed || errs == "" || strings.Contains(errs, words.notUsed) || strings.Contains(errs, noAnswer[lang]) {
				t.Errorf("%s, %s: exit %d, stderr %q", name, lang, code, errs)
			}
			if _, err := os.Lstat(save); err == nil {
				t.Errorf("%s, %s: a key file was left behind", name, lang)
			}
			t.Logf("%s, %s: %s", name, lang, strings.TrimSpace(errs))
		}
		if requests.Load() != 2 {
			t.Errorf("%s: %d requests reached Fipni, want 2", name, requests.Load())
		}
		server.Close()
	}
}

// shortJoinWait makes fipni join give up after a moment, for one test.
func shortJoinWait(t *testing.T) {
	saved := joinTimeout
	joinTimeout = 300 * time.Millisecond
	t.Cleanup(func() { joinTimeout = saved })
}

// A computer that never answers (off, asleep, or a firewall that drops the
// packets): the time runs out before any connection is made, so the code
// never left this computer, and the words say so, as for a refused one. The
// dial waits until it is given up, with no network at all. M15 step 10.
func TestJoinWhenNothingAnswersInTime(t *testing.T) {
	shortJoinWait(t)
	saved := joinDial
	dials := new(atomic.Int32)
	joinDial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		dials.Add(1)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { joinDial = saved })
	url := "http://127.0.0.1:1" // never reached: the dial above stands in for every connection
	for lang, words := range joinWords {
		save := filepath.Join(t.TempDir(), "k.key")
		start := time.Now()
		code, _, errs := runJoin(lang, strings.NewReader(fakeCode+"\n"), "--url", url, "--save", save)
		if code != exitFailed || !strings.Contains(errs, noAnswer[lang]+" "+url+". ") || !strings.Contains(errs, connectDoc[lang]) ||
			!strings.Contains(errs, words.notUsed) {
			t.Errorf("%s: exit %d, stderr %q", lang, code, errs)
		}
		if waited := time.Since(start); waited < joinTimeout {
			t.Errorf("%s: gave up after %v, before the time ran out", lang, waited)
		}
		if _, err := os.Lstat(save); err == nil {
			t.Errorf("%s: a key file was left behind", lang)
		}
	}
	if dials.Load() != 2 {
		t.Errorf("%d dials, want 2", dials.Load())
	}
}

// A Fipni that takes the code and then never answers: the time runs out after
// the connection was made, so the code may have been used, and the words must
// not say it was not, nor that nothing answered. M15 step 10.
func TestJoinWhenTheReplyTimesOut(t *testing.T) {
	shortJoinWait(t)
	requests := new(atomic.Int32)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		io.ReadAll(r.Body)
		<-release
	}))
	defer server.Close()
	defer close(release)
	for lang, words := range joinWords {
		save := filepath.Join(t.TempDir(), "k.key")
		code, _, errs := runJoin(lang, strings.NewReader(fakeCode+"\n"), "--url", server.URL, "--save", save)
		if code != exitFailed || !strings.Contains(errs, "Client.Timeout") || strings.Contains(errs, words.notUsed) || strings.Contains(errs, noAnswer[lang]) {
			t.Errorf("%s: exit %d, stderr %q", lang, code, errs)
		}
		if _, err := os.Lstat(save); err == nil {
			t.Errorf("%s: a key file was left behind", lang)
		}
		t.Logf("%s: %s", lang, strings.TrimSpace(errs))
	}
	if requests.Load() != 2 {
		t.Errorf("%d requests reached Fipni, want 2", requests.Load())
	}
}

// Something that takes the connection and never sets up encryption: something is there, so it
// is not said that nothing answered, and the code was not sent, so not that it may be used.
func TestJoinWhenEncryptionNeverComes(t *testing.T) {
	shortJoinWait(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0") // the system takes connections for it
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ca := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(ca, tlscert.PEM(newStandInCertificate(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	for lang, words := range joinWords {
		save := filepath.Join(t.TempDir(), "k.key")
		code, _, errs := runJoin(lang, strings.NewReader(fakeCode+"\n"), "--url", "https://"+listener.Addr().String(), "--ca", ca, "--save", save)
		if code != exitFailed || !strings.Contains(errs, "Client.Timeout") || strings.Contains(errs, words.notUsed) ||
			strings.Contains(errs, noAnswer[lang]) || strings.Contains(errs, "--replace") {
			t.Errorf("%s: exit %d, stderr %q", lang, code, errs)
		}
	}
}

// Without encryption, a code and a key go only to this computer: to every address of its own
// that "listen" takes, and to no name, as a name can lead elsewhere.
func TestPlainAddressesAreThisComputersOwn(t *testing.T) {
	for address, fine := range map[string]bool{
		"http://127.0.0.1:8765": true, "http://127.0.0.2:8765": true, "http://127.255.0.1:8765/": true, "http://[::1]:8765": true,
		"https://192.168.1.2:8766": true, "https://my-pc:8766": true,
		"http://192.168.1.2:8765": false, "http://128.0.0.1:8765": false, "http://0.0.0.0:8765": false, "http://[fd00::5]:8765": false,
		"http://localhost:8765": false, "http://127.0.0.1.example.com": false, "http://my-pc:8765": false,
		"http://127.0.0.1@example.com": false, "ftp://127.0.0.1": false,
	} {
		if _, err := safeURL(address); (err == nil) != fine {
			t.Errorf("%s: %v", address, err)
		}
		// What "listen" takes, a command must take too, or the one under an invite is refused.
		if host, ok := strings.CutPrefix(address, "http://"); ok && fine {
			if err := config.CheckLocal(strings.TrimSuffix(host, "/")); err != nil {
				t.Errorf("listen: %v", err)
			}
		}
	}
}

// --ca with nothing after it, as when a variable is empty, is not the same as no --ca: that
// would trust whatever certificate this computer trusts.
func TestJoinWithAnEmptyCA(t *testing.T) {
	url, requests := fakeFipni(t)
	input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
	code, _, errs := runJoin("en", input, "--url", url, "--save", filepath.Join(t.TempDir(), "k.key"), "--ca=")
	if code != exitUsage || !strings.Contains(errs, "Usage:") || input.read || requests.Load() != 0 {
		t.Errorf("exit %d, asked %v, %d requests: %s", code, input.read, requests.Load(), errs)
	}
}

// A --save path starting with "~/" (or "~\" on Windows, where PowerShell leaves
// "~" alone for native commands) saves to the person's home folder, and an
// existing file there is still caught before the invite code is asked for.
func TestJoinExpandsTildePath(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(work)

	url, requests := fakeFipni(t)
	paths := []struct {
		name string
		save string
		file string
	}{
		{"forward slash", "~/joined.key", filepath.Join(home, "joined.key")},
	}
	if runtime.GOOS == "windows" {
		paths = append(paths, struct {
			name string
			save string
			file string
		}{"windows backslash", `~\joined-win.key`, filepath.Join(home, "joined-win.key")})
	}

	for i, tc := range paths {
		code, out, errs := runJoin("en", strings.NewReader(fakeCode+"\n"), "--url", url, "--save", tc.save)
		if code != exitOK || !strings.Contains(out, tc.file) {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q", tc.name, code, out, errs)
		}
		data, err := os.ReadFile(tc.file)
		if err != nil || !strings.HasPrefix(strings.TrimSpace(string(data)), "fipni_") {
			t.Fatalf("%s: key at %s: %v, %q", tc.name, tc.file, err, string(data))
		}
		if _, err := os.Lstat(filepath.Join(work, "~")); err == nil {
			t.Errorf("%s: a literal ~ folder was created in the working directory", tc.name)
		}
		if int(requests.Load()) != i+1 {
			t.Errorf("%s: %d requests, want %d", tc.name, requests.Load(), i+1)
		}

		// Trying the same tilde path again is refused before asking for the code.
		input := &watchedInput{text: strings.NewReader(fakeCode + "\n")}
		code, out, errs = runJoin("en", input, "--url", url, "--save", tc.save)
		if code != exitFailed || out != "" || !strings.Contains(errs, tc.file+" "+joinWords["en"].exists) ||
			!strings.Contains(errs, joinWords["en"].notUsed) || input.read {
			t.Errorf("%s existing: exit %d, read %v, stdout %q, stderr %q", tc.name, code, input.read, out, errs)
		}
	}
}
