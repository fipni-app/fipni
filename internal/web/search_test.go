package web_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
)

// The web page can search: keyword matches with a link, a path and a
// snippet; a replaced page says so; a search where no page had every word says
// so; empty and overlong words get a friendly message. Search only reads.
func TestTheWebPageSearchesByWords(t *testing.T) {
	s := newSite(t)
	session := s.login()
	s.create("alice", core.NewPage{Path: "garden/watering", Title: "Watering <b>plan</b>",
		Content: "Water the tomatoes on Fridays, after the sun is down."})
	s.create("alice", core.NewPage{Path: "old", Title: "Old times",
		Content: "**Replaced 2026-01-05:** [new](/garden/watering)\n\nThe old watering plan."})
	s.create("alice", core.NewPage{Path: "garden/new", Title: "New", Content: "x"})

	body(t, s.get("GET", "/web/", session), http.StatusOK, []string{
		`method="get" action="/web/search"`, `name="q"`, ">Search</button>",
	}, "By meaning")

	body(t, s.get("GET", "/web/search", session), http.StatusOK, []string{"Type words to search for."}, "Matches")
	body(t, s.get("GET", "/web/search?q=", session), http.StatusOK, []string{"Type words to search for."})
	body(t, s.get("GET", "/web/search?q="+url.QueryEscape(strings.Repeat("a", 501)), session),
		http.StatusOK, []string{"Those search words are too long."})

	found := s.get("GET", "/web/search?q=tomatoes", session)
	body(t, found, http.StatusOK, []string{
		"<h2>Matches</h2>",
		`<a href="/web/page/garden/watering">Watering &lt;b&gt;plan&lt;/b&gt;</a>`,
		`<span class="path">garden/watering</span>`,
		"tomatoes",
	}, "<b>plan</b>", "By meaning")

	body(t, s.get("GET", "/web/search?q=watering", session), http.StatusOK, []string{
		"This page no longer holds: it was replaced on 2026-01-05.",
		`The newer page: <a href="/web/page/garden/watering">garden/watering</a>`,
	})

	body(t, s.get("GET", "/web/search?q=zzzxnotaword", session), http.StatusOK, []string{"No pages match those words."})

	// No page has both words, so the page with one is shown, and the page
	// says that not every word was found. When a page has every word, it
	// does not say that.
	body(t, s.get("GET", "/web/search?q="+url.QueryEscape("tomatoes zzzxnotaword"), session), http.StatusOK, []string{
		"No page had every word, so these have at least one.",
		`<a href="/web/page/garden/watering">`,
	})
	body(t, found, http.StatusOK, nil, "No page had every word")

	es := newSiteWith(t, "es", nil)
	body(t, es.get("GET", "/web/search", es.login()), http.StatusOK, []string{"Escribe palabras para buscar.", ">Buscar</button>"})
}

// With the AI helper on, search shows a By meaning section under the word
// matches. With it off, that section is left out.
func TestTheWebPageSearchByMeaning(t *testing.T) {
	off := newSite(t)
	off.create("alice", core.NewPage{Path: "food/pancakes", Title: "Pancakes", Content: "Pancake batter: flour, eggs, milk."})
	body(t, off.get("GET", "/web/search?q=flour", off.login()), http.StatusOK, []string{"Pancakes"}, "By meaning")

	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		data := []map[string]any{}
		for i, text := range in.Input {
			text = strings.ToLower(text)
			numbers := []float64{0.1}
			for _, word := range []string{"backup", "copy", "archive", "pancake", "flour", "server"} {
				numbers = append(numbers, float64(strings.Count(text, word)))
			}
			data = append(data, map[string]any{"index": i, "embedding": numbers})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": in.Model, "data": data})
	}))
	t.Cleanup(model.Close)

	on := newSiteWith(t, "en", func(c *config.Config) { c.AIURL = model.URL; c.AIModel = "fake-embed" })
	client := ai.New(config.Config{AIURL: model.URL, AIModel: "fake-embed"})
	on.service.UseAI(client)
	worker := &ai.Worker{Client: client, Pages: on.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	on.create("alice", core.NewPage{Path: "ops/nightly", Title: "Nightly copy", Content: "Run the backup copy to the archive disk."})
	on.create("alice", core.NewPage{Path: "food/pancakes", Title: "Pancakes", Content: "Pancake batter: flour, eggs, milk."})
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}

	page := on.get("GET", "/web/search?q=backup", on.login()).Body.String()
	body(t, on.get("GET", "/web/search?q=backup", on.login()), http.StatusOK, []string{
		"<h2>Matches</h2>",
		`<a href="/web/page/ops/nightly">Nightly copy</a>`,
		"<h2>By meaning</h2>",
		`<a href="/web/page/food/pancakes">Pancakes</a>`,
	})
	if strings.Index(page, "<h2>Matches</h2>") > strings.Index(page, "<h2>By meaning</h2>") {
		t.Error("By meaning is not below the word matches")
	}

	es := newSiteWith(t, "es", func(c *config.Config) { c.AIURL = model.URL; c.AIModel = "fake-embed" })
	es.service.UseAI(client)
	esWorker := &ai.Worker{Client: client, Pages: es.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	es.create("alice", core.NewPage{Path: "comida/tortitas", Title: "Tortitas", Content: "Masa: flour, eggs."})
	if _, err := esWorker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	body(t, es.get("GET", "/web/search?q=flour", es.login()), http.StatusOK, []string{"<h2>Por el significado</h2>", "Tortitas"})
}

// A keyword match is highlighted with <mark>, not shown as the "**" that
// marks it for agents. The rest of the snippet is escaped: HTML written in a
// page shows as text and never runs.
func TestSearchSnippetsHighlightMatches(t *testing.T) {
	s := newSite(t)
	session := s.login()
	s.create("alice", core.NewPage{Path: "garden/watering", Title: "Watering",
		Content: "Give the <script>tomatoes</script> water & shade on Fridays."})
	page := s.get("GET", "/web/search?q=tomatoes", session).Body.String()
	snippet := between(t, page, `<p class="snippet">`, "</p>")
	if !strings.Contains(snippet, "&lt;script&gt;<mark>tomatoes</mark>&lt;/script&gt;") || !strings.Contains(snippet, "&amp; shade") {
		t.Errorf("the match is not highlighted, or the text is not escaped: %s", snippet)
	}
	if strings.Contains(snippet, "**") || strings.Contains(page, "<script>") {
		t.Errorf("raw marks or HTML in the snippet: %s", snippet)
	}

	// A "**" of the page's own with no partner after it stays as it is.
	s.create("alice", core.NewPage{Path: "maths", Title: "Maths", Content: "Plant the onions in 2**3 rows."})
	page = s.get("GET", "/web/search?q=onions", session).Body.String()
	if snippet := between(t, page, `<p class="snippet">`, "</p>"); !strings.Contains(snippet, "<mark>onions</mark> in 2**3 rows.") {
		t.Errorf("a lone ** in the page: %s", snippet)
	}
}

// When the AI helper cannot be asked, the page says the search by meaning did
// not run, and does not also say that no page is close in meaning: it does
// not know. When it ran but some pages are not counted yet, it says that, and
// that none of the others is close.
func TestAFailedSearchByMeaningDoesNotSayNothingIsClose(t *testing.T) {
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	s := newSiteWith(t, "en", func(c *config.Config) { c.AIURL = broken.URL; c.AIModel = "fake-embed" })
	s.service.UseAI(ai.New(config.Config{AIURL: broken.URL, AIModel: "fake-embed"}))
	s.create("alice", core.NewPage{Path: "ops/nightly", Title: "Nightly", Content: "Run the backup."})
	body(t, s.get("GET", "/web/search?q=backup", s.login()), http.StatusOK, []string{
		"<h2>By meaning</h2>", "search by meaning did not run",
	}, "No pages close in meaning.")

	waiting := newSiteWith(t, "en", func(c *config.Config) { c.AIURL = broken.URL; c.AIModel = "fake-embed" })
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"model": "fake-embed", "data": []map[string]any{{"index": 0, "embedding": []float64{1, 0}}}})
	}))
	t.Cleanup(model.Close)
	waiting.service.UseAI(ai.New(config.Config{AIURL: model.URL, AIModel: "fake-embed"}))
	waiting.create("alice", core.NewPage{Path: "ops/nightly", Title: "Nightly", Content: "Run the backup."})
	body(t, waiting.get("GET", "/web/search?q=backup", waiting.login()), http.StatusOK, []string{
		"<h2>By meaning</h2>", "not counted by meaning yet", "No pages close in meaning.",
	}, "did not run")
}
