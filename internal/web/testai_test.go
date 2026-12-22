package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/settings"
)

// The test says how the saved connection is, in plain words, and sends only its one
// sentence, only where the settings say.
func TestTestAIConnection(t *testing.T) {
	const path = "/web/settings/test-ai"
	var mu sync.Mutex
	var texts []string
	answer := "fake"
	hold := make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Input []string }
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		texts = append(texts, in.Input...)
		name := answer
		mu.Unlock()
		switch name {
		case "broken":
			http.Error(w, "the server repeats: "+strings.Join(in.Input, ""), http.StatusInternalServerError)
			return
		case "slow":
			<-hold
		}
		json.NewEncoder(w).Encode(map[string]any{"model": name, "data": []map[string]any{{"index": 0, "embedding": []float64{1, 2}}}})
	}))
	defer model.Close()
	defer close(hold)
	becomes := func(name string) { mu.Lock(); answer = name; mu.Unlock() }

	s := newSiteWith(t, "en", func(c *config.Config) { c.AIURL, c.AIModel = model.URL, "fake" })
	s.create("alice", core.NewPage{Path: "private", Title: "Private", Content: "page text"})
	session := s.login()
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, "Test AI connection")
	body(t, s.button(path, session, ""), http.StatusOK, []string{"Connected: the model fake at " + model.URL + " answered in ", " ms."}, "does not work")
	becomes("another")
	want(t, s.button(path, session, ""), http.StatusOK, "The AI connection does not work: ")
	becomes("broken")
	body(t, s.button(path, session, ""), http.StatusOK, []string{"The AI connection does not work: ", "500"}, "the server repeats")

	becomes("slow")
	was := settings.TestAILimit
	settings.TestAILimit = 50 * time.Millisecond
	want(t, s.button(path, session, ""), http.StatusOK, "no answer within 45 seconds")
	settings.TestAILimit = was
	mu.Lock()
	if want := slices.Repeat([]string{"Is the connection working?"}, 4); !slices.Equal(texts, want) {
		t.Errorf("sent: %q", texts)
	}
	texts = nil
	mu.Unlock()

	// It is protected like the other buttons, and an address in the request is
	// not used.
	form := url.Values{"csrf": {s.csrf(session)}, "ai_url": {model.URL}}
	want(t, s.postDevices(path, "", form), http.StatusUnauthorized, "Log in first")
	want(t, s.postDevices(path, session, url.Values{}), http.StatusForbidden, "Nothing was changed")
	want(t, s.postDevices(path, session, form, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }), http.StatusForbidden, "Nothing was changed")
	want(t, s.get("GET", path, session), http.StatusMethodNotAllowed, "only shows")
	off := newSite(t)
	session = off.login()
	body(t, off.get("GET", "/web/settings", session), http.StatusOK, []string{"The AI helper is off. Save an address"}, `action="/web/settings/test-ai"`)
	form.Set("csrf", off.csrf(session))
	want(t, off.postDevices(path, session, form), http.StatusOK, "The AI connection does not work: the AI helper is off")
	mu.Lock()
	defer mu.Unlock()
	if len(texts) != 0 {
		t.Errorf("a refused test sent %q", texts)
	}

	gone := newSiteWith(t, "es", func(c *config.Config) { c.AIURL, c.AIModel = "http://127.0.0.1:1", "fake" })
	want(t, gone.button(path, gone.login(), ""), http.StatusOK, "La conexión con la IA no funciona: ")
}
