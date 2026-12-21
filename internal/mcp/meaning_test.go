package mcp_test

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

// The search tool gives by_meaning, closest first, only when the AI helper
// is on (M11); without it the answer has no such field.
func TestSearchToolByMeaning(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		data := []map[string]any{}
		for i, text := range body.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{0.1, float64(strings.Count(strings.ToLower(text), "backup"))}})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": body.Model, "data": data})
	}))
	t.Cleanup(model.Close)

	off := start(t)
	a := off.agent(t)
	a.ok("create_page", map[string]any{"path": "ops/copy", "title": "Backup copy", "content": "backup"})
	if got := a.ok("search", map[string]any{"query": "backup"}); got["by_meaning"] != nil || got["meaning_note"] != nil {
		t.Errorf("helper off: %v", got)
	}

	on := start(t)
	client := ai.New(config.Config{AIURL: model.URL, AIModel: "fake-embed"})
	on.service.UseAI(client)
	b := on.agent(t)
	b.ok("create_page", map[string]any{"path": "ops/copy", "title": "Backup copy", "content": "# Nightly\n\nbackup backup"})
	b.ok("create_page", map[string]any{"path": "food/pancakes", "title": "Pancakes", "content": "flour"})
	worker := &ai.Worker{Client: client, Pages: on.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := b.ok("search", map[string]any{"query": "a backup"})
	list, _ := got["by_meaning"].([]any)
	if len(list) != 2 || got["meaning_note"] != nil {
		t.Fatalf("by meaning: %v", got)
	}
	first, _ := list[0].(map[string]any)
	if first["path"] != "ops/copy" || first["similarity"].(float64) <= list[1].(map[string]any)["similarity"].(float64) {
		t.Errorf("order: %v", list)
	}
	// Each shows the part of the page that is closest; no heading, no field.
	second, _ := list[1].(map[string]any)
	if _, found := second["heading"]; first["heading"] != "Nightly" || first["snippet"] != "backup backup" || found || second["snippet"] != "flour" {
		t.Errorf("heading and snippet: %v", list)
	}
	// A page found only by meaning says it was replaced too.
	b.ok("update_page", map[string]any{"path": "food/pancakes", "base_revision": 1, "content": "**Replaced 2026-01-05:** [new](/ops/copy)\n\nflour"})
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	list, _ = b.ok("search", map[string]any{"query": "a backup"})["by_meaning"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["replaced"] != nil || !isReplaced(list[1], "2026-01-05", "ops/copy") {
		t.Errorf("replaced: %v", list)
	}
	b.ok("create_page", map[string]any{"path": "ops/new", "title": "New", "content": "backup"})
	got = b.ok("search", map[string]any{"query": "backup"})
	if note, _ := got["meaning_note"].(string); !strings.Contains(note, "1 page(s) are not counted by meaning yet") {
		t.Errorf("note: %v", got["meaning_note"])
	}
}
