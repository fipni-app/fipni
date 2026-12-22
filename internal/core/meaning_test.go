package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// meaningWords are the fake model's "meanings": a text's numbers count these
// words, plus one, so that texts about the same things come out close.
var meaningWords = []string{"backup", "copy", "archive", "pancake", "flour", "server"}

func fakeNumbers(text string) []float64 {
	text = strings.ToLower(text)
	numbers := []float64{0.1}
	for _, w := range meaningWords {
		numbers = append(numbers, float64(strings.Count(text, w)))
	}
	return numbers
}

// fakeModel answers like LM Studio and counts requests; down makes it fail.
func fakeModel(t *testing.T, down *atomic.Bool) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if down != nil && down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		data := []map[string]any{}
		for i, text := range body.Input {
			data = append(data, map[string]any{"index": i, "embedding": fakeNumbers(text)})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": body.Model, "data": data})
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func withAI(t *testing.T, address string) (*Service, *ai.Worker) {
	t.Helper()
	s := newService(t, approvalsOff)
	settings := config.Config{AIURL: address, AIModel: "fake-embed"}
	client := ai.New(settings)
	s.UseAI(client)
	return s, &ai.Worker{Client: client, Pages: s.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func meaningPaths(hits []MeaningHit) string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Path)
	}
	return strings.Join(out, " ")
}

// By meaning finds pages that share none of the words searched for, closest
// first, inside the folder and tag asked for; the word results stay exactly
// as they are without the helper.
func TestSearchByMeaning(t *testing.T) {
	model, _ := fakeModel(t, nil)
	s, worker := withAI(t, model.URL)
	s.mustJoin(t, "bot")
	for _, p := range []NewPage{
		{Path: "ops/nightly", Title: "Nightly copy", Content: "Run the backup copy to the archive disk.", Tags: []string{"ops"}},
		{Path: "ops/web", Title: "Web server", Content: "Restart the server after a change.", Tags: []string{"ops"}},
		{Path: "food/pancakes", Title: "Pancakes", Content: "Pancake batter: flour, eggs, milk."},
		{Path: "notes/archive", Title: "Old archive", Content: "Where the archive and backup disks are.", Tags: []string{"notes"}},
	} {
		if _, err := s.Create("bot", p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Closest first; the last two share nothing with the words, so they tie
	// (0.003) and come in path order.
	got, err := s.Search("bot", store.SearchQuery{Text: "backup archive copy"})
	if err != nil || got.MeaningNote != nil {
		t.Fatalf("search: %v, note %v", err, got.MeaningNote)
	}
	if p := meaningPaths(got.ByMeaning); p != "ops/nightly notes/archive food/pancakes ops/web" {
		t.Errorf("by meaning: %s", p)
	}
	if s := got.ByMeaning; s[0].Similarity != 0.943 || s[1].Similarity != 0.775 || s[3].Similarity != 0.003 {
		t.Errorf("similarities: %+v", got.ByMeaning)
	}
	// The word results are the store's, untouched.
	words, err := s.store.Search(store.SearchQuery{Text: "backup archive copy", Limit: defaultSearchLimit})
	if err != nil || len(got.Hits) != len(words.Hits) || got.Partial != words.Partial {
		t.Errorf("word results changed: %+v against %+v", got.SearchResult, words)
	}

	inFolder, _ := s.Search("bot", store.SearchQuery{Text: "backup", Folder: "notes"})
	if p := meaningPaths(inFolder.ByMeaning); p != "notes/archive" {
		t.Errorf("folder: %s", p)
	}
	tagged, _ := s.Search("bot", store.SearchQuery{Text: "backup", Tag: "ops"})
	if p := meaningPaths(tagged.ByMeaning); p != "ops/nightly ops/web" {
		t.Errorf("tag: %s", p)
	}
	limited, _ := s.Search("bot", store.SearchQuery{Text: "backup", Limit: 1})
	if len(limited.ByMeaning) != 1 {
		t.Errorf("limit 1: %d", len(limited.ByMeaning))
	}

	// A page just written is not counted yet, and the note says how many.
	if _, err := s.Create("bot", NewPage{Path: "ops/new", Title: "New backup page"}); err != nil {
		t.Fatal(err)
	}
	waiting, _ := s.Search("bot", store.SearchQuery{Text: "backup"})
	if waiting.MeaningNote == nil || !strings.Contains(waiting.MeaningNote.Error(), "1 page(s) are not counted by meaning yet") ||
		strings.Contains(meaningPaths(waiting.ByMeaning), "ops/new") {
		t.Errorf("waiting: %v, %s", waiting.MeaningNote, meaningPaths(waiting.ByMeaning))
	}
	// Trashed: gone from by meaning at once.
	if _, err := s.Delete("bot", "ops/nightly", 1); err != nil {
		t.Fatal(err)
	}
	trashed, _ := s.Search("bot", store.SearchQuery{Text: "backup"})
	if strings.Contains(meaningPaths(trashed.ByMeaning), "ops/nightly") {
		t.Errorf("a trashed page found by meaning: %s", meaningPaths(trashed.ByMeaning))
	}
}

// All of a long page counts, also past its first 16,000 characters, which was
// all there was before. It is found once, by its closest chunk, with that
// chunk's heading and how it starts.
func TestSearchByMeaningFindsTheEndOfALongPage(t *testing.T) {
	model, _ := fakeModel(t, nil)
	s, worker := withAI(t, model.URL)
	s.mustJoin(t, "bot")
	var content strings.Builder
	for i := range 8 {
		if i == 6 {
			fmt.Fprintf(&content, "## Sunday **breakfast**\n\n%s\n", strings.Repeat("Pancake batter needs flour.\n", 110))
			continue
		}
		fmt.Fprintf(&content, "## Server part %d\n\n%s\n", i, strings.Repeat("Restart the server by hand.\n", 110))
	}
	if at := strings.Index(content.String(), "Pancake"); at < 16000 {
		t.Fatalf("the pancakes are at %d", at)
	}
	s.mustCreate(t, "bot", "long", content.String())
	s.mustCreate(t, "bot", "web", "The server, with one pancake.")
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := s.Search("bot", store.SearchQuery{Text: "pancake flour"})
	if err != nil || got.MeaningNote != nil {
		t.Fatalf("search: %v, note %v", err, got.MeaningNote)
	}
	if p := meaningPaths(got.ByMeaning); p != "long web" {
		t.Fatalf("by meaning: %s", p)
	}
	first := got.ByMeaning[0]
	want := strings.Repeat("Pancake batter needs flour. ", 8)[:199] + "…"
	if first.Similarity < 0.9 || first.Heading != "Sunday **breakfast**" || first.Snippet != want {
		t.Errorf("the long page: %v, heading %q, snippet %q", first.Similarity, first.Heading, first.Snippet)
	}
	if h := got.ByMeaning[1]; h.Heading != "" || h.Snippet != "The server, with one pancake." {
		t.Errorf("the short page: heading %q, snippet %q", h.Heading, h.Snippet)
	}
}

// What a hit shows of its page: never the heading twice, and nothing at all
// once the page is no longer the one the chunk was cut from.
func TestShowChunk(t *testing.T) {
	s := newService(t, approvalsOff)
	s.mustJoin(t, "bot")
	const all = -1 // to the end of the page
	for i, c := range []struct {
		content               string
		start, end, headingAt int
		heading, snippet      string
	}{
		{"Only words,\non two lines.", 0, all, -1, "", "Only words, on two lines."},
		{"# Top\n\nBelow it.", 0, all, 0, "Top", "Below it."},
		{"\n\n# Top ##\nBelow it.", 0, all, 2, "Top", "Below it."},
		{"Top\n===\n\nBelow it.", 0, all, 0, "Top", "Below it."},
		{"Top\n---\nBelow it.", 0, all, 0, "Top", "Below it."},
		{"# Top\n= 3, the sum", 0, all, 0, "Top", "= 3, the sum"},
		{"# Only a heading", 0, all, 0, "Only a heading", ""},
		{"# Top\n\nFirst. Second.", 14, all, 0, "Top", "Second."}, // its heading is before it
		{"First. Second.", 0, 6, -1, "", "First."},
		{"", 0, all, -1, "", ""},
		{strings.Repeat("ñ", 200), 0, all, -1, "", strings.Repeat("ñ", 200)},
		{strings.Repeat("ñ", 201), 0, all, -1, "", strings.Repeat("ñ", 199) + "…"},
		// Places that are not in the page are never used.
		{"Short.", 0, 99, -1, "", ""},
		{"Short.", 4, 2, -1, "", ""},
		{"Short.", -1, 2, -1, "", ""},
		{"Short. More.", 0, 6, 8, "", ""},
	} {
		r := s.mustCreate(t, "bot", fmt.Sprintf("p/%d", i), c.content)
		if c.end == all {
			c.end = len(c.content)
		}
		h := MeaningHit{Record: r.Record}
		s.showChunk(&h, store.AIChunk{Start: c.start, End: c.end, HeadingAt: c.headingAt})
		if h.Heading != c.heading || h.Snippet != c.snippet {
			t.Errorf("%q: heading %q, snippet %q", c.content, h.Heading, h.Snippet)
		}
	}

	old := s.mustCreate(t, "bot", "changing", "The old words.")
	chunk := store.AIChunk{End: 5, HeadingAt: -1}
	content := "New words, to be cut nowhere."
	if _, err := s.Update("bot", "changing", 1, store.Change{Content: &content}); err != nil {
		t.Fatal(err)
	}
	h := MeaningHit{Record: old.Record}
	if s.showChunk(&h, chunk); h.Snippet != "" {
		t.Errorf("cut from a newer text: %q", h.Snippet)
	}
	if _, err := s.Move("bot", "changing", 2, "moved"); err != nil {
		t.Fatal(err)
	}
	if s.showChunk(&h, chunk); h.Snippet != "" {
		t.Errorf("cut from a moved page: %q", h.Snippet)
	}
}

// A page whose file was changed outside Fipni is still found, by the text Fipni
// saved, but nothing of the new text is shown: nobody has accepted it.
func TestNoSnippetOfAnOutsideChange(t *testing.T) {
	model, _ := fakeModel(t, nil)
	s, dir, _ := tidyInstall(t)
	client := ai.New(config.Config{AIURL: model.URL, AIModel: "fake-embed"})
	s.UseAI(client)
	s.mustCreate(t, "alice", "a", "The backup.")
	worker := &ai.Worker{Client: client, Pages: s.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "pages", "a.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	search := func() MeaningHit {
		t.Helper()
		got, err := s.Search("alice", store.SearchQuery{Text: "backup"})
		if err != nil || len(got.ByMeaning) != 1 {
			t.Fatalf("%+v, %v", got.ByMeaning, err)
		}
		return got.ByMeaning[0]
	}
	if h := search(); h.Snippet != "The backup." {
		t.Errorf("before: %q", h.Snippet)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), "The backup.", "By hand, yes.", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if h := search(); h.Snippet != "" || h.Heading != "" {
		t.Errorf("after: %q, %q", h.Heading, h.Snippet)
	}
}

// Without the helper, a search is exactly what it was: no meaning, no note.
// With it, a search by folder or tag alone sends nothing to the model.
func TestSearchWithoutMeaning(t *testing.T) {
	plain := newService(t)
	plain.mustJoin(t, "bot")
	if _, err := plain.Create("bot", NewPage{Path: "a", Title: "Backup", Tags: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	got, err := plain.Search("bot", store.SearchQuery{Text: "backup"})
	if err != nil || got.ByMeaning != nil || got.MeaningNote != nil || len(got.Hits) != 1 {
		t.Errorf("helper off: %+v, %v", got, err)
	}

	model, requests := fakeModel(t, nil)
	s, _ := withAI(t, model.URL)
	s.mustJoin(t, "bot")
	if _, err := s.Create("bot", NewPage{Path: "a", Title: "Backup", Tags: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []store.SearchQuery{{Tag: "x"}, {Folder: "a"}, {Text: "   "}} {
		got, _ := s.Search("bot", q)
		if got.ByMeaning != nil {
			t.Errorf("%+v: by meaning ran", q)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests for searches without words", n)
	}
}

// When the model cannot be asked, the word results come back as always, with
// a note; and an agent without the right to read pages sends nothing.
func TestSearchByMeaningFailsSoftly(t *testing.T) {
	var down atomic.Bool
	model, requests := fakeModel(t, &down)
	s, worker := withAI(t, model.URL)
	s.mustJoin(t, "bot")
	if _, err := s.Create("bot", NewPage{Path: "a", Title: "Backup notes", Content: "backup"}); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	down.Store(true)
	begin := time.Now()
	got, err := s.Search("bot", store.SearchQuery{Text: "backup"})
	if err != nil || len(got.Hits) != 1 || got.ByMeaning == nil || len(got.ByMeaning) != 0 ||
		got.MeaningNote == nil || !strings.Contains(got.MeaningNote.Error(), "search by meaning did not run") ||
		!strings.Contains(got.MeaningNote.Error(), "status 503") {
		t.Errorf("model down: %+v, %v", got, err)
	}
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("took %v", took)
	}

	down.Store(false)
	before := requests.Load()
	code, _, err := Invite(s.store.Access, store.Person, "writer", time.Hour, false, []string{RightSecretNames})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search("writer", store.SearchQuery{Text: "backup"}); err == nil {
		t.Error("an agent without pages-read searched")
	}
	if n := requests.Load(); n != before {
		t.Errorf("a refused search sent %d requests", n-before)
	}
}

// A model that does not answer holds a search only meaningTimeout, then the
// word results come with a note.
func TestSearchByMeaningDoesNotWait(t *testing.T) {
	release := make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	t.Cleanup(model.Close)
	t.Cleanup(func() { close(release) })
	old := meaningTimeout
	meaningTimeout = 300 * time.Millisecond
	t.Cleanup(func() { meaningTimeout = old })

	s, _ := withAI(t, model.URL)
	s.mustJoin(t, "bot")
	if _, err := s.Create("bot", NewPage{Path: "a", Title: "Backup"}); err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	got, err := s.Search("bot", store.SearchQuery{Text: "backup"})
	took := time.Since(begin)
	if err != nil || len(got.Hits) != 1 || got.MeaningNote == nil || !strings.Contains(got.MeaningNote.Error(), "did not run") {
		t.Errorf("slow model: %+v, %v", got, err)
	}
	if took > 3*time.Second {
		t.Errorf("the search waited %v", took)
	}
}

// Pages that look alike: a pair at exactly AlikeAt is listed, one just below
// is not. Since M12 they are on the health page with the tidy-up check's near
// copies, marked by meaning, at most 50 with the total, most alike first.
func TestAlikePairs(t *testing.T) {
	plain := newService(t)
	if h, err := plain.PersonHealth(time.Now()); err != nil || h.AI.On || h.Tidy.Meaning || len(h.Tidy.NearCopies) != 0 {
		t.Errorf("helper off: %+v, %v", h, err)
	}

	model, _ := fakeModel(t, nil)
	s, _ := withAI(t, model.URL)
	s.mustJoin(t, "bot")
	saveWith := func(path, content string, numbers ...float32) {
		t.Helper()
		r, err := s.Create("bot", NewPage{Path: path, Title: path, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.store.SaveAIVector(store.AIVector{PageID: r.ID, Hash: r.Hash, Model: s.ai.Load().Model(), Numbers: numbers, Characters: 1, Chunks: []store.AIChunk{{HeadingAt: -1, Numbers: numbers}}}); err != nil {
			t.Fatal(err)
		}
	}
	save := func(path string, numbers ...float32) { t.Helper(); saveWith(path, "", numbers...) }
	save("base", 1, 0)
	save("at", 0.9, float32(math.Sqrt(1-0.81)))
	// On the other side of "base", so it is far from "at" (0.62).
	save("below", 0.899, -float32(math.Sqrt(1-0.899*0.899)))
	h, err := s.PersonHealth(time.Now())
	near := h.Tidy.NearCopies
	if err != nil || !h.Tidy.Meaning || h.Tidy.NearCopiesTotal != 1 || len(near) != 1 || near[0].A.Path != "at" || near[0].B.Path != "base" ||
		!near[0].ByMeaning || near[0].ByWords || near[0].Meaning != 0.9 {
		t.Fatalf("threshold: %+v, %v", near, err)
	}
	if h.AI.Address != model.URL || h.AI.Model != "fake-embed" || h.AI.Prefixed || h.AI.State.Done != 3 || h.AI.AlikeAt != 0.9 {
		t.Errorf("report: %+v", h.AI)
	}

	// 11 more pages all alike: 55 pairs among them, plus "base" and "at"
	// with each other and with none of these (they point elsewhere). Each
	// has a word of its own that is not its topic, so they are not sibling
	// starter pages, which are never near copies.
	for i := range 11 {
		saveWith(fmt.Sprintf("same/%02d", i), fmt.Sprintf("Kept by team %c.", 'a'+i), 0, 1)
	}
	h, _ = s.PersonHealth(time.Now())
	if h.Tidy.NearCopiesTotal != 56 || len(h.Tidy.NearCopies) != maxTidy {
		t.Errorf("%d listed of %d", len(h.Tidy.NearCopies), h.Tidy.NearCopiesTotal)
	}
	// Most alike first, so the pair at 0.9 is the one left out.
	for _, pair := range h.Tidy.NearCopies {
		if pair.Meaning != 1 {
			t.Errorf("listed before closer pairs: %s and %s at %v", pair.A.Path, pair.B.Path, pair.Meaning)
		}
	}
}
