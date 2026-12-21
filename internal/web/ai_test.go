package web_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
)

// The health page's AI helper part (M11): off says so; on says where text
// goes, how far it has got and the latest failure. Pages that look alike are with
// the tidy-up check's near copies (M12), marked by meaning.
func TestTheHealthPageAIHelper(t *testing.T) {
	off := newSite(t)
	body(t, off.get("GET", "/web/health", off.login()), http.StatusOK,
		[]string{"AI helper", "Off: Fipni sends page text nowhere. Only you turn it on, by setting ai_url in config.json."},
		"Partly counted", "Pages that look alike")

	// A fake model: each length of a text's first word gets its own
	// direction, so pages starting with words of the same length come out
	// identical, and others far apart.
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		data := []map[string]any{}
		for i, text := range in.Input {
			numbers := []float64{0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01}
			numbers[len(strings.Fields(text)[0])%8] = 1
			data = append(data, map[string]any{"index": i, "embedding": numbers})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": in.Model, "data": data})
	}))
	t.Cleanup(model.Close)
	on := newSiteWith(t, "en", func(c *config.Config) { c.AIURL = model.URL; c.AIModel = "fake-embed" })
	client := ai.New(config.Config{AIURL: model.URL, AIModel: "fake-embed"})
	on.service.UseAI(client)
	worker := &ai.Worker{Client: client, Pages: on.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	on.service.UseAIStatus(func() ai.Status {
		s := worker.Status()
		s.LastError, s.ErrorAt = "status <503>", time.Now()
		return s
	})
	session := on.login()
	body(t, on.get("GET", "/web/health", session), http.StatusOK, []string{
		"On: page text and search words go to the model fake-embed at " + model.URL + ".",
		"0 of 0 page(s) are counted by meaning; 0 waiting.", "Since Fipni started: no page sent yet.",
		"The AI helper is on: pairs of pages at a similarity of 0.9 or more are added to the near copies, by meaning (0 page(s) not counted yet).",
		"None: no two pages have 0.5 or more of their 3-word runs in common.",
		"Pairs of pages that look alike (a similarity of 0.9 or more) are with the near copies, in the tidy-up check above.",
	}, "search_document:")

	on.create("alice", core.NewPage{Path: "a/router", Title: "Router", Content: "settings"})
	on.create("alice", core.NewPage{Path: "b/router-copy", Title: "Router", Content: "settings again"})
	on.create("alice", core.NewPage{Path: "c/pancakes", Title: "Pancakes", Content: "flour"})
	on.create("alice", core.NewPage{Path: "d/long", Title: "A", Content: strings.Repeat("x", 4*ai.MaxText+500)})
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	on.create("alice", core.NewPage{Path: "e/new", Title: "New", Content: "not sent yet"})
	body(t, on.get("GET", "/web/health", session), http.StatusOK, []string{
		"4 of 5 page(s) are counted by meaning; 1 waiting.", "Since Fipni started: 4 page(s) sent, the latest at ",
		"The latest try failed, at ", "status &lt;503&gt;", "The pages wait; Fipni tries again every 30 seconds.",
		"(1 page(s) not counted yet)",
		`<td><a href="/web/page/a/router">Router</a> <span class="path">a/router</span></td><td><a href="/web/page/b/router-copy">Router</a> <span class="path">b/router-copy</span></td><td class="num">0.000</td><td class="num">1.000</td></tr>`,
	}, "Partly counted", "status <503>", `c/pancakes</span></td><td class="num">`, `c/pancakes</span></td><td><a`)

	// A nomic model: the page says Fipni adds its prefixes.
	nomic := newSite(t)
	nomic.service.UseAI(ai.New(config.Config{AIURL: model.URL, AIModel: "text-embedding-nomic-embed-text-v1.5@q8_0"}))
	body(t, nomic.get("GET", "/web/health", nomic.login()), http.StatusOK, []string{
		"On: page text and search words go to the model text-embedding-nomic-embed-text-v1.5@q8_0 at",
		"Fipni adds this model&#39;s prefixes (search_document: before pages, search_query: before searches).",
	})

	es := newSiteWith(t, "es", nil)
	body(t, es.get("GET", "/web/health", es.login()), http.StatusOK,
		[]string{"Ayudante de IA", "Desactivado: Fipni no envía el texto de las páginas a ninguna parte."})
}

// The health page never says the model read more than is
// known. It shows how many pages and chunks count, and one of three things
// about the model: it reads enough for a whole chunk; it reads less, as a
// warning; or its server does not say, and then only what Fipni sent.
func TestTheHealthPageSaysWhatTheModelReads(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		data := []map[string]any{}
		for i := range in.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{1, 0}})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": in.Model, "data": data})
	}))
	t.Cleanup(model.Close)
	const enough, little, unknown = "enough for a whole chunk", "Careful: the model reads only", "The model server has not said"
	const suficiente, poco, desconocido = "suficiente para un trozo entero", "Cuidado: el modelo solo lee", "El servidor del modelo no ha dicho"
	for _, c := range []struct {
		language string
		reads    int
		want     []string
		not      []string
	}{
		{"en", 2048, []string{`<p class="good">The model reads up to 2048 tokens at once, its server says: enough for a whole chunk.</p>`}, []string{little, unknown}},
		{"en", 8192, []string{"The model reads up to 8192 tokens at once"}, []string{little, unknown}},
		{"en", 2047, []string{`<p class="bad">Careful: the model reads only 2047 tokens at once, its server says, and a chunk can need up to 2048.`}, []string{enough, unknown}},
		{"en", 0, []string{"Characters sent: 9014. The model server has not said how much the model reads at once"}, []string{enough, little}},
		{"es", 2048, []string{"El modelo lee hasta 2048 tokens de una vez"}, []string{poco, desconocido}},
		{"es", 512, []string{`<p class="bad">Cuidado: el modelo solo lee 512 tokens de una vez`}, []string{suficiente, desconocido}},
		{"es", 0, []string{"Caracteres enviados: 9014. El servidor del modelo no ha dicho cuánto lee"}, []string{suficiente, poco}},
	} {
		site := newSiteWith(t, c.language, func(c *config.Config) { c.AIURL = model.URL; c.AIModel = "fake-embed" })
		client := ai.New(config.Config{AIURL: model.URL, AIModel: "fake-embed"})
		site.service.UseAI(client)
		site.service.UseAIStatus(func() ai.Status { return ai.Status{ModelReads: c.reads} })
		site.create("alice", core.NewPage{Path: "long", Title: "Long", Content: strings.Repeat("Ten words.", 900)})
		site.create("alice", core.NewPage{Path: "short", Title: "Short", Content: "x"})
		worker := &ai.Worker{Client: client, Pages: site.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		if _, err := worker.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		// 4 chunks: 3 of the long page, whose 9,000 characters pass two
		// chunks of 4,000, and the short one's.
		counted := []string{"2 of 2 page(s) are counted by meaning; 0 waiting.",
			"in pieces (chunks) of at most 4000 characters, so that all of it counts: 4 chunk(s) for the pages counted."}
		if c.language == "es" {
			counted = []string{"2 de 2 página(s) cuentan", "en trozos (chunks) de como mucho 4000 caracteres, para que cuente toda: 4 trozo(s) de las páginas contadas."}
		}
		body(t, site.get("GET", "/web/health", site.login()), http.StatusOK, append(counted, c.want...), append(c.not, "16000", "Characters counted", "Partly counted")...)
	}
}
