package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
)

// With the AI helper on, each by_meaning entry of GET /search shows the part
// of the page that is closest: its nearest heading, if there is one, and how
// it starts.
func TestSearchByMeaningShowsTheClosestPart(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		data := []map[string]any{}
		for i, text := range in.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{0.1, float64(strings.Count(strings.ToLower(text), "backup"))}})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": in.Model, "data": data})
	}))
	t.Cleanup(model.Close)
	c := newClient(t, "en")
	helper := ai.New(config.Config{AIURL: model.URL, AIModel: "fake-embed"})
	c.service.UseAI(helper)
	c.do("POST", "/api/v1/pages", `{"path":"ops/copy","title":"Copy","content":"# Nightly\n\nThe backup."}`, 201)
	c.do("POST", "/api/v1/pages", `{"path":"pancakes","title":"Pancakes","content":"Flour."}`, 201)
	worker := &ai.Worker{Client: helper, Pages: c.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	list, _ := c.do("GET", "/api/v1/search?q=backup", "", 200)["by_meaning"].([]any)
	if len(list) != 2 {
		t.Fatalf("by_meaning: %v", list)
	}
	first, second := list[0].(map[string]any), list[1].(map[string]any)
	if first["path"] != "ops/copy" || first["heading"] != "Nightly" || first["snippet"] != "The backup." {
		t.Errorf("first: %v", first)
	}
	if _, found := second["heading"]; found || second["snippet"] != "Flour." {
		t.Errorf("second: %v", second)
	}

	// A page found only by meaning says it was replaced too.
	c.do("PUT", "/api/v1/pages/pancakes", `{"base_revision":1,"content":"**Replaced 2026-01-05:** [new](/ops/copy)\n\nFlour."}`, 200)
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	list, _ = c.do("GET", "/api/v1/search?q=backup", "", 200)["by_meaning"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["replaced"] != nil || !isReplaced(list[1], "2026-01-05", "ops/copy") {
		t.Errorf("replaced: %v", list)
	}
}
