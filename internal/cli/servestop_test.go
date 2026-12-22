package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/core"
)

// served is a "fipni serve" that runs inside the test, with a browser that a
// one-time link has let in.
type served struct {
	t             *testing.T
	address       string // host and port
	session, csrf string
	ask           context.CancelFunc // asks it to stop, as Ctrl+C does
	ended         chan string        // how it ended: its exit code and what it printed
}

// serve closes the install's own hold on the data and runs the server on it.
func (in install) serve() *served {
	in.t.Helper()
	code, _, err := core.NewWebLink(in.store.Access, time.Now())
	if err != nil {
		in.t.Fatal(err)
	}
	if err := in.store.Close(); err != nil {
		in.t.Fatal(err)
	}
	ctx, ask := context.WithCancel(context.Background())
	s := &served{t: in.t, ask: ask, ended: make(chan string, 1)}
	read, write := io.Pipe()
	exit := make(chan int, 1)
	go func() {
		getenv := func(string) string { return "" }
		exit <- Run(ctx, []string{"serve", "--data", in.dir}, getenv, strings.NewReader(""), write, write)
		write.Close()
	}()
	address := make(chan string, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		var printed strings.Builder
		for lines := bufio.NewScanner(read); lines.Scan(); {
			printed.WriteString(lines.Text() + "\n")
			if at := regexp.MustCompile(`http://(127\.0\.0\.1:\d+)`).FindStringSubmatch(lines.Text()); at != nil {
				select {
				case address <- at[1]:
				default:
				}
			}
		}
		s.ended <- fmt.Sprintf("exit %d\n%s", <-exit, printed.String())
	}()
	in.t.Cleanup(func() { ask(); <-finished })
	select {
	case s.address = <-address:
	case ended := <-s.ended:
		in.t.Fatalf("the server did not start: %s", ended)
	}

	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	reply, err := browser.Get("http://" + s.address + "/web/login?code=" + code)
	if err != nil {
		in.t.Fatal(err)
	}
	reply.Body.Close()
	if len(reply.Cookies()) != 1 {
		in.t.Fatalf("login: %d %v", reply.StatusCode, reply.Cookies())
	}
	s.session = reply.Cookies()[0].Value
	request, _ := http.NewRequest("GET", "http://"+s.address+"/web/settings", nil)
	request.Header.Set("Cookie", "fipni_web="+s.session)
	if reply, err = browser.Do(request); err != nil {
		in.t.Fatal(err)
	}
	page, err := io.ReadAll(reply.Body)
	reply.Body.Close()
	token := regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`).FindSubmatch(page)
	if err != nil || token == nil {
		in.t.Fatalf("the Settings page: %d %v", reply.StatusCode, err)
	}
	s.csrf = string(token[1])
	browser.CloseIdleConnections()
	return s
}

// press sends one of the web page's forms, over a connection of its own that
// takes in little at a time, and reads nothing of the answer.
func (s *served) press(path string) net.Conn {
	s.t.Helper()
	conn, err := net.Dial("tcp", s.address)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { conn.Close() })
	if err := conn.(*net.TCPConn).SetReadBuffer(4 << 10); err != nil {
		s.t.Fatal(err)
	}
	form := url.Values{"csrf": {s.csrf}}.Encode()
	fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nOrigin: http://%s\r\nCookie: fipni_web=%s\r\n"+
		"Content-Type: application/x-www-form-urlencoded\r\nContent-Length: %d\r\n\r\n%s", path, s.address, s.address, s.session, len(form), form)
	return conn
}

// stops asks the server to stop, and checks that it does so at once and well.
func (s *served) stops(during string) {
	s.t.Helper()
	asked := time.Now()
	s.ask()
	select {
	case ended := <-s.ended:
		if !strings.HasPrefix(ended, "exit 0\n") || !strings.Contains(ended, "Fipni stopped.") {
			s.t.Errorf("a stop during %s: %s", during, ended)
		}
	case <-time.After(30 * time.Second):
		s.t.Fatalf("a stop during %s still waits after %v", during, time.Since(asked).Round(time.Second))
	}
}

// Fipni stops at once, and says so, while a browser takes its time over a
// download: what is left of it is cut off, and that is no failed stop.
func TestAStopDoesNotWaitForADownload(t *testing.T) {
	in := newInstall(t)
	// More than the computer keeps on its way for a browser that reads nothing,
	// and nothing a ZIP can make smaller. Backups hold this folder too.
	big := make([]byte, 8<<20)
	rand.NewChaCha8([32]byte{}).Read(big)
	if err := os.MkdirAll(filepath.Join(in.dir, "conflicts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(in.dir, "conflicts", "big"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	in.configText(`{"listen": "127.0.0.1:0", "backup_every": "off"}`)
	made, err := backup.Create(in.store, backup.Options{DataDir: in.dir, Dir: in.dir + "-backups", Kind: backup.Manual, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(made.File); err != nil || info.Size() < 8<<20 {
		t.Fatalf("the backup is too small for this test: %v %v", info.Size(), err)
	}

	s := in.serve()
	conn := s.press("/web/settings/download")
	status, err := bufio.NewReaderSize(conn, 16).ReadString('\n')
	if err != nil || !strings.Contains(status, "200 OK") {
		t.Fatalf("the download did not begin: %q %v", status, err)
	}
	s.stops("a download")
}

// It does not wait for the model's server either, which can take 45 seconds.
func TestAStopDoesNotWaitForATestOfTheAIHelper(t *testing.T) {
	asked, hold := make(chan struct{}, 10), make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" { // the helper's own question at the start
			http.NotFound(w, r)
			return
		}
		asked <- struct{}{}
		<-hold
	}))
	defer model.Close()
	defer close(hold)
	in := newInstall(t)
	in.configText(`{"listen": "127.0.0.1:0", "backup_every": "off", "ai_url": "` + model.URL + `", "ai_model": "fake"}`)
	s := in.serve()
	conn := s.press("/web/settings/test-ai")
	select {
	case <-asked:
	case <-time.After(20 * time.Second):
		t.Fatal("the model's server was not asked")
	}
	s.stops("a test of the AI helper")
	if page, err := io.ReadAll(conn); err != nil || !strings.Contains(string(page), "Fipni is being stopped") {
		t.Errorf("the page does not say why the test ended: %v\n%s", err, page)
	}
}

// A request that has not ended when the wait is over is cut off, and Fipni still
// stops as it was asked to.
func TestAStopCutsOffWhatIsStillRunning(t *testing.T) {
	was := stopWait
	stopWait = 50 * time.Millisecond
	defer func() { stopWait = was }()
	in := newInstall(t)
	in.configText(`{"listen": "127.0.0.1:0", "backup_every": "off"}`)
	s := in.serve()
	conn, err := net.Dial("tcp", s.address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Half a form: Fipni waits for the rest, a minute at most.
	fmt.Fprintf(conn, "POST /web/logout HTTP/1.1\r\nHost: %s\r\nOrigin: http://%s\r\nCookie: fipni_web=%s\r\n"+
		"Content-Type: application/x-www-form-urlencoded\r\nContent-Length: 100\r\nExpect: 100-continue\r\n\r\n", s.address, s.address, s.session)
	if reading, err := bufio.NewReader(conn).ReadString('\n'); err != nil || !strings.Contains(reading, "100") {
		t.Fatalf("Fipni does not wait for the form: %q %v", reading, err)
	}
	s.stops("half a form")
}

// Systemd gives a service longer to stop than Fipni itself waits for a request
// that is running.
func TestAServiceMayFinishItsRequests(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "service", "*.service"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no service file found: %v", err)
	}
	for _, name := range files {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(`(?m)^TimeoutStopSec=(\w+)\r?$`).FindSubmatch(text)
		if m == nil {
			t.Errorf("%s does not say how long a stop may take", name)
			continue
		}
		if limit, err := time.ParseDuration(string(m[1])); err != nil || limit <= stopWait {
			t.Errorf("%s: %s to stop, but Fipni takes up to %v", name, m[1], stopWait)
		}
	}
}
