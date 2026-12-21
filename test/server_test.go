package test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

type running struct {
	cmd        *exec.Cmd
	url, token string
	output     chan string // everything printed to stdout, sent at exit
}

var address = regexp.MustCompile(`http://127\.0\.0\.1:\d+`)

// start runs "fipni serve" on a free port and waits until it is listening.
func start(t *testing.T, fipni, dir string) *running {
	t.Helper()
	cmd := exec.Command(fipni, "serve", "--data", dir)
	cmd.Env = append(os.Environ(), "FIPNI_LANG=en")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })

	found, output := make(chan string, 1), make(chan string, 1)
	go func() {
		var all strings.Builder
		lines := bufio.NewScanner(stdout)
		for lines.Scan() {
			all.WriteString(lines.Text() + "\n")
			// Only the first address is the server's: later lines can name
			// others (the AI helper's, M11), and must not block the reading.
			if url := address.FindString(lines.Text()); url != "" {
				select {
				case found <- url:
				default:
				}
			}
		}
		output <- all.String()
	}()
	select {
	case url := <-found:
		return &running{cmd, url, keyFor(t, fipni, dir, url), output}
	case <-time.After(20 * time.Second):
		t.Fatal("the server did not start")
		return nil
	}
}

func (r *running) request(method, path string, body any) (int, map[string]any, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, r.url+path, reader)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+r.token)
	reply, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer reply.Body.Close()
	var out map[string]any
	err = json.NewDecoder(reply.Body).Decode(&out)
	return reply.StatusCode, out, err
}

// dataDir makes a data folder whose config lets the system pick an unused port.
func dataDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, dir, `{"listen":"127.0.0.1:0"}`)
	return dir
}

func command(fipni string, args ...string) (string, error) {
	// A command that should be refused must not leave the test waiting for ever.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fipni, args...)
	cmd.Env = append(os.Environ(), "FIPNI_LANG=en")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = fmt.Errorf("the command did not finish: %w", ctx.Err())
	}
	return string(out), err
}

func TestServerStopsCleanlyAndHidesTheKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix signals")
	}
	fipni, dir := build(t), dataDir(t)
	server := start(t, fipni, dir)
	status, _, err := server.request("POST", "/api/v1/pages", map[string]any{"path": "p", "title": "T", "content": "c"})
	if err != nil || status != 201 {
		t.Fatalf("create: %d %v", status, err)
	}

	// While it runs, no second process may touch the data.
	for _, args := range [][]string{{"serve"}, {"check"}, {"reindex"}, {"accept", "p"}, {"revert", "p"}} {
		full := append([]string{args[0], "--data", dir}, args[1:]...)
		if out, err := command(fipni, full...); err == nil || !strings.Contains(out, "Another Fipni process") {
			t.Errorf("%v while serving: %v %s", args, err, out)
		}
	}

	if err := server.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	printed := <-server.output
	if err := server.cmd.Wait(); err != nil {
		t.Fatalf("unclean stop: %v", err)
	}
	if !strings.Contains(printed, "Fipni stopped.") || strings.Contains(printed, server.token) {
		t.Errorf("unexpected output (a key must never be printed):\n%s", strings.ReplaceAll(printed, server.token, "<KEY>"))
	}
	if out, err := command(fipni, "check", "--data", dir); err != nil || !strings.Contains(out, "Check passed") {
		t.Errorf("check: %v %s", err, out)
	}
}

func TestCheckDoesNotCreateAFolder(t *testing.T) {
	fipni := build(t)
	missing := filepath.Join(t.TempDir(), "typo")
	if out, err := command(fipni, "check", "--data", missing); err == nil {
		t.Errorf("check of a missing folder passed: %s", out)
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("check created the folder")
	}
}

// Kill the real program, with no chance to tidy up, while it is saving. Every
// save it confirmed must still be there, and files and database must agree.
func TestKillWhileSaving(t *testing.T) {
	fipni, dir := build(t), dataDir(t)
	// Saving as fast as it can is what this test does, so the runaway brake,
	// which is there to stop exactly that, is turned off.
	writeConfig(t, dir, `{"listen":"127.0.0.1:0","brake_window":"off"}`)
	confirmed := map[string]int{} // path -> last confirmed revision
	for round := range 8 {
		server := start(t, fipni, dir)
		path := fmt.Sprintf("stress/page-%d", round)
		first := make(chan struct{})
		done := make(chan int)
		go func() {
			last := 0
			defer func() { done <- last }()
			status, _, err := server.request("POST", "/api/v1/pages", map[string]any{"path": path, "title": "T", "content": "1"})
			close(first)
			if err != nil || status != 201 {
				return
			}
			for last = 1; ; {
				status, _, err := server.request("PUT", "/api/v1/pages/"+path,
					map[string]any{"base_revision": last, "content": fmt.Sprint(last + 1)})
				if err != nil || status != 200 {
					return
				}
				last++
			}
		}()
		<-first
		time.Sleep(time.Duration(5+round*17) * time.Millisecond)
		server.cmd.Process.Kill()
		confirmed[path] = <-done
		server.cmd.Wait()
	}

	if out, err := command(fipni, "check", "--data", dir); err != nil {
		t.Fatalf("check after the kills: %v\n%s", err, out)
	}
	server := start(t, fipni, dir)
	total := 0
	for path, last := range confirmed {
		status, page, err := server.request("GET", "/api/v1/pages/"+path, nil)
		if err != nil || status != 200 {
			t.Fatalf("%s: %d %v", path, status, err)
		}
		// One save may have finished without its reply arriving.
		revision := int(page["revision"].(float64))
		if revision != last && revision != last+1 {
			t.Errorf("%s: confirmed revision %d, found %d", path, last, revision)
		}
		if page["content"] != fmt.Sprint(revision) {
			t.Errorf("%s: revision %d holds %q", path, revision, page["content"])
		}
		total += last
	}
	t.Logf("%d confirmed saves survived 8 kills", total)
}

var inviteCode = regexp.MustCompile(`fipni_invite_[0-9a-f]+`)

func invite(t *testing.T, fipni, dir, name string, options ...string) string {
	t.Helper()
	args := append(append([]string{"invite", "--data", dir}, options...), name)
	out, err := command(fipni, args...)
	code := inviteCode.FindString(out)
	if err != nil || code == "" {
		t.Fatalf("invite: %v %s", err, inviteCode.ReplaceAllString(out, "<code>"))
	}
	return code
}

// join runs "fipni join" the way a person would, typing the code.
func join(fipni, url, code, keyFile string, options ...string) (string, error) {
	cmd := exec.Command(fipni, append([]string{"join", "--url", url, "--save", keyFile}, options...)...)
	cmd.Env = append(os.Environ(), "FIPNI_LANG=en")
	cmd.Stdin = strings.NewReader(code + "\n")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// keyFor returns the key of the agent "tester", inviting it the first time. The
// key file is kept beside the data folder.
func keyFor(t *testing.T, fipni, dir, url string) string {
	t.Helper()
	keyFile := dir + ".tester-key"
	if _, err := os.Stat(keyFile); err != nil {
		if out, err := join(fipni, url, invite(t, fipni, dir, "tester"), keyFile); err != nil {
			t.Fatalf("join: %v %s", err, out)
		}
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(key))
}
