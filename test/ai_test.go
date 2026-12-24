package test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeModel is a stand-in for the AI helper's model server (M11) that counts
// every request for embeddings and keeps the texts, so a test can show what
// Fipni sent, or that it sent nothing. It answers like LM Studio, with the
// model it was asked for. Asked how much the model reads at once, it answers
// like Ollama; that question holds only the model's name, and is not counted.
func fakeModel(t *testing.T) (*httptest.Server, *atomic.Int64) {
	server, requests, _ := fakeModelTexts(t)
	return server, requests
}

func fakeModelTexts(t *testing.T) (*httptest.Server, *atomic.Int64, func() []string) {
	t.Helper()
	server, requests, texts := newFakeModel()
	t.Cleanup(server.Close)
	return server, requests, texts
}

// newFakeModel starts the fake model server; the caller closes it.
func newFakeModel() (*httptest.Server, *atomic.Int64, func() []string) {
	var requests atomic.Int64
	var mu sync.Mutex
	var texts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/show" {
			if body, _ := io.ReadAll(r.Body); string(body) != `{"model":"fake-embed"}` {
				http.Error(w, "more than the model's name", http.StatusBadRequest)
				return
			}
			io.WriteString(w, `{"parameters":"num_ctx    8192","model_info":{"general.architecture":"nomic-bert","nomic-bert.context_length":2048}}`)
			return
		}
		requests.Add(1)
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/v1/embeddings" {
			http.Error(w, "not an embeddings request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		texts = append(texts, body.Input...)
		mu.Unlock()
		data := []map[string]any{}
		for i, text := range body.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{float64(len(text)), 1}})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": body.Model, "data": data})
	}))
	return server, &requests, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), texts...)
	}
}

// The startup text says whether the AI helper is on and where page text
// goes; off is the default, and with it off a model server running on this
// computer hears nothing from Fipni.
func TestAIHelperAtStartup(t *testing.T) {
	fipni := build(t)
	model, requests := fakeModel(t)

	// Off on purpose, whatever FIPNI_TEST_AI says: this part is about the
	// default (dataDir would turn the helper on in the other two modes).
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"listen":"127.0.0.1:0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	server := start(t, fipni, dir)
	if status, _, err := server.request("POST", "/api/v1/pages",
		map[string]any{"path": "test/ai-off", "title": "AI off", "content": "a page about backups"}); err != nil || status != 201 {
		t.Fatalf("write with the helper off: %d %v", status, err)
	}
	if status, body, err := server.request("GET", "/api/v1/search?q=backups", nil); err != nil || status != 200 {
		t.Fatalf("search with the helper off: %d %v", status, err)
	} else if _, found := body["by_meaning"]; found || len(body) != 2 {
		t.Errorf("the search answer changed with the helper off: %v", body)
	}
	server.cmd.Process.Kill()
	server.cmd.Wait()
	if out := <-server.output; !strings.Contains(out, "AI helper: off. Fipni sends page text nowhere") ||
		strings.Contains(out, "AI helper: on") {
		t.Errorf("start-up text, off:\n%s", out)
	}

	dir = filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `{"listen":"127.0.0.1:0","ai_url":"` + model.URL + `/","ai_model":"fake-embed"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	server = start(t, fipni, dir)
	// One answer means Fipni is serving, so every startup line is out.
	if _, _, err := server.request("GET", "/api/v1/templates", nil); err != nil {
		t.Fatal(err)
	}
	server.cmd.Process.Kill()
	server.cmd.Wait()
	if out := <-server.output; !strings.Contains(out, "AI helper: on. Page text and search words go to the model fake-embed at "+model.URL+" (") ||
		strings.Contains(out, "Careful:") {
		t.Errorf("start-up text, on:\n%s", out)
	}

	// An address that is not this computer gets a warning at startup. 192.0.2.1
	// is kept for documentation: nothing answers there.
	if err := os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(`{"listen":"127.0.0.1:0","ai_url":"http://192.0.2.1:1234","ai_model":"fake-embed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	server = start(t, fipni, dir)
	// One answer means Fipni is serving, so every startup line is out.
	if _, _, err := server.request("GET", "/api/v1/templates", nil); err != nil {
		t.Fatal(err)
	}
	server.cmd.Process.Kill()
	server.cmd.Wait()
	if out := <-server.output; !strings.Contains(out, "Careful: http://192.0.2.1:1234 is not this computer, so page text and search words leave this computer.") {
		t.Errorf("start-up text, elsewhere:\n%s", out)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("the model server was sent %d requests", n)
	}
}

// A name and password in ai_url stop Fipni from starting, and are not shown.
func TestAIHelperAddressWithAPassword(t *testing.T) {
	fipni := build(t)
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `{"listen":"127.0.0.1:0","ai_url":"http://someone:fake-password-2@127.0.0.1:1234","ai_model":"m"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := command(fipni, "serve", "--data", dir)
	if err == nil || !strings.Contains(out, "ai_url must be the model server's address") ||
		strings.Contains(out, "fake-password-2") || strings.Contains(out, "someone") {
		t.Errorf("serve: %v\n%s", err, out)
	}
	if out, _ := command(fipni, "setup", "show", "--data", dir); strings.Contains(out, "fake-password-2") {
		t.Errorf("setup show printed the password:\n%s", out)
	}
}

func aiDataDir(t *testing.T, address string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `{"listen":"127.0.0.1:0","ai_url":"` + address + `","ai_model":"fake-embed"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func createPage(t *testing.T, server *running, path, title, content string) {
	t.Helper()
	status, _, err := server.request("POST", "/api/v1/pages", map[string]any{"path": path, "title": title, "content": content})
	if err != nil || status != 201 {
		t.Fatalf("create %s: %d %v", path, status, err)
	}
}

// With the helper on, the pages are sent to the model in the background:
// those already there when Fipni starts, and those written while it runs.
// With it off, the same pages reach no model.
func TestAIHelperSendsPages(t *testing.T) {
	fipni := build(t)
	model, requests, texts := fakeModelTexts(t)

	off := dataDir(t)
	server := start(t, fipni, off)
	createPage(t, server, "test/one", "Backups", "The nightly copy.")
	server.cmd.Process.Kill()
	server.cmd.Wait()

	// The same data folder, now with the helper on.
	settings := `{"listen":"127.0.0.1:0","ai_url":"` + model.URL + `","ai_model":"fake-embed"}`
	if err := os.WriteFile(filepath.Join(off, "config.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("%d requests while the helper was off", n)
	}
	server = start(t, fipni, off)
	waitFor(t, func() bool { return contains(texts(), "Backups\n\nThe nightly copy.") }, "the page there at start")
	createPage(t, server, "test/two", "Pancakes", "Flour and eggs.")
	waitFor(t, func() bool { return contains(texts(), "Pancakes\n\nFlour and eggs.") }, "a page written while running")

	// REST search: by_meaning beside the word results, closest first (the
	// fake model's numbers are the text's length, so the query's length
	// decides), with the similarity; the query was sent too.
	// The model has the page a moment before Fipni has saved its answer.
	var status int
	var body map[string]any
	var err error
	waitFor(t, func() bool {
		status, body, err = server.request("GET", "/api/v1/search?q=nightly", nil)
		return err != nil || status != 200 || body["meaning_note"] == nil
	}, "both pages counted by meaning")
	if err != nil || status != 200 {
		t.Fatalf("search: %d %v", status, err)
	}
	meaning, _ := body["by_meaning"].([]any)
	if len(meaning) != 2 || body["meaning_note"] != nil {
		t.Fatalf("by_meaning: %v", body)
	}
	if first, _ := meaning[0].(map[string]any); first["path"] == nil || first["similarity"] == nil || first["title"] == nil ||
		(first["snippet"] != "The nightly copy." && first["snippet"] != "Flour and eggs.") {
		t.Errorf("a by_meaning entry: %v", first)
	}
	if results, _ := body["results"].([]any); len(results) != 1 {
		t.Errorf("word results: %v", body["results"])
	}
	if !contains(texts(), "nightly") {
		t.Errorf("the query was not sent: %q", texts())
	}

	// The health page, as the person sees it after fipni web: what the
	// worker of this very server sent.
	out, err := command(fipni, "web", "--data", off)
	link := regexp.MustCompile(`http://127\.0\.0\.1:\d+/\S+`).FindString(out)
	if err != nil || link == "" {
		t.Fatalf("fipni web: %v (a link found: %v)", err, link != "")
	}
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	// The link names the configured address (port 0 in tests): keep its
	// path, and use the address the server really has. The error is not
	// shown: it would hold the login code.
	if reply, err := browser.Get(server.url + address.ReplaceAllString(link, "")); err != nil || reply.StatusCode != 200 {
		t.Fatal("login failed")
	} else {
		reply.Body.Close()
	}
	reply, err := browser.Get(server.url + "/web/health")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(reply.Body)
	reply.Body.Close()
	for _, want := range []string{"On: page text and search words go to the model fake-embed", "2 of 2 page(s) are counted by meaning; 0 waiting.",
		"Since Fipni started: 2 page(s) sent", "2 chunk(s) for the pages counted.",
		"The model reads up to 2048 tokens at once, its server says: enough for a whole chunk."} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the health page lacks %q", want)
		}
	}
	server.cmd.Process.Kill()
	server.cmd.Wait()
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// waitFor waits for a background step: the worker looks again every 2 s.
func waitFor(t *testing.T, done func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("not done in time: %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The helper is never in the way: with its model server gone, pages are
// written, read and searched as always, without waiting for it.
func TestAIHelperDownChangesNothing(t *testing.T) {
	fipni := build(t)
	gone := httptest.NewServer(http.NotFoundHandler())
	address := gone.URL
	gone.Close()

	server := start(t, fipni, aiDataDir(t, address))
	for i, path := range []string{"test/a", "test/b", "test/c"} {
		begin := time.Now()
		createPage(t, server, path, "Page", "words about backups "+path)
		if took := time.Since(begin); took > 2*time.Second {
			t.Errorf("write %d took %v", i, took)
		}
	}
	if status, body, err := server.request("GET", "/api/v1/search?q=backups", nil); err != nil || status != 200 {
		t.Errorf("search: %d %v %v", status, body, err)
	} else if results, _ := body["results"].([]any); len(results) != 3 {
		t.Errorf("search found %d: %v", len(results), body)
	} else if note, _ := body["meaning_note"].(string); !strings.Contains(note, "search by meaning did not run") {
		t.Errorf("no note that meaning did not run: %v", body)
	}
	if status, _, err := server.request("GET", "/api/v1/pages/test/a", nil); err != nil || status != 200 {
		t.Errorf("read: %d %v", status, err)
	}
	server.cmd.Process.Kill()
	server.cmd.Wait()
}

// TestRealModelSearch runs only when FIPNI_REAL_AI_URL and FIPNI_REAL_AI_MODEL
// name a real model server (see internal/ai/real_test.go). It starts the real
// program on a throwaway data folder with three made-up pages, waits for
// them to be counted, and searches by meaning over REST.
func TestRealModelSearch(t *testing.T) {
	address, modelName := os.Getenv("FIPNI_REAL_AI_URL"), os.Getenv("FIPNI_REAL_AI_MODEL")
	if address == "" || modelName == "" {
		t.Skip("no real model server named (FIPNI_REAL_AI_URL, FIPNI_REAL_AI_MODEL)")
	}
	fipni := build(t)
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `{"listen":"127.0.0.1:0","ai_url":"` + address + `","ai_model":"` + modelName + `"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	server := start(t, fipni, dir)
	createPage(t, server, "test/nightly", "Re-running the nightly copy", "Stop the timer, run the job by hand, check the archive.")
	createPage(t, server, "test/web", "Web server", "Restart the web server after changing its certificate.")
	createPage(t, server, "test/pancakes", "Pancakes", "A recipe for pancakes with flour, eggs and milk.")
	var body map[string]any
	waitFor(t, func() bool {
		_, body, _ = server.request("GET", "/api/v1/search?q="+strings.ReplaceAll("how do I restart the backup", " ", "+"), nil)
		meaning, _ := body["by_meaning"].([]any)
		return len(meaning) == 3 && body["meaning_note"] == nil
	}, "three pages counted")
	results, _ := body["results"].([]any)
	t.Logf("by words: %d results (partial %v)", len(results), body["partial"])
	for _, item := range body["by_meaning"].([]any) {
		hit := item.(map[string]any)
		t.Logf("by meaning: %.3f  %s", hit["similarity"], hit["path"])
	}
	if last := body["by_meaning"].([]any)[2].(map[string]any); last["path"] != "test/pancakes" {
		t.Errorf("the pancake recipe is not last: %v", body["by_meaning"])
	}
	server.cmd.Process.Kill()
	server.cmd.Wait()
}
