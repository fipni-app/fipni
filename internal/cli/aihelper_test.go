package cli

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// countingModel is a model server that counts the texts it is sent.
func countingModel(t *testing.T) (settings config.Config, texts *atomic.Int64) {
	t.Helper()
	texts = &atomic.Int64{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			http.NotFound(w, r)
			return
		}
		var in struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		texts.Add(int64(len(in.Input)))
		data := []map[string]any{}
		for i := range in.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{1, 2}})
		}
		json.NewEncoder(w).Encode(map[string]any{"model": in.Model, "data": data})
	}))
	t.Cleanup(server.Close)
	settings = config.Default()
	settings.AIURL, settings.AIModel = server.URL, "fake"
	return settings, texts
}

func newPage(path string) core.NewPage {
	return core.NewPage{Path: path, Title: path, Content: "text"}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting for: %s", what)
		}
	}
}

// The AI helper follows the person's settings while Fipni runs: off, it sends
// nothing; turned on, it sends the pages; moved to another server, it sends them
// there and nothing more to the first; turned off, nothing to either. Once
// closed, it never starts again.
func TestTheAIHelperFollowsTheSettings(t *testing.T) {
	in := newInstall(t)
	first, firstTexts := countingModel(t)
	second, secondTexts := countingModel(t)
	second.AIModel = "other"
	page := func(path string) {
		t.Helper()
		if _, err := in.service.Create("alice", newPage(path)); err != nil {
			t.Fatal(err)
		}
	}
	on := func() bool {
		report, err := in.service.PersonHealth(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return report.AI.On
	}
	page("one")
	h := &aiHelper{ctx: context.Background(), service: in.service, pages: in.store, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	defer h.close()

	h.follow(config.Default())
	if on() || h.stop != nil {
		t.Error("the helper runs while it is off")
	}
	h.follow(first)
	eventually(t, "the page sent to the first server", func() bool { return firstTexts.Load() == 1 })
	if !on() {
		t.Error("the health page says the helper is off")
	}
	// It counts a page once the answer is saved, a moment after it was sent.
	eventually(t, "the count of pages sent", func() bool {
		report, err := in.service.PersonHealth(time.Now())
		return err == nil && report.AI.Status.Sent == 1
	})
	again := first
	again.BackupKeep = 3
	h.follow(again)
	if report, err := in.service.PersonHealth(time.Now()); err != nil || report.AI.Status.Sent != 1 {
		t.Errorf("another setting started the worker again: %+v %v", report.AI.Status, err)
	}
	h.follow(second)
	eventually(t, "the page sent to the second server", func() bool { return secondTexts.Load() == 1 })
	eventually(t, "the health page's count", func() bool {
		report, err := in.service.PersonHealth(time.Now())
		return err == nil && report.AI.Model == "other" && report.AI.Status.Sent == 1
	})

	h.follow(config.Default())
	page("two")
	if on() || h.stop != nil {
		t.Error("the helper still runs after it was turned off")
	}
	if a, b := firstTexts.Load(), secondTexts.Load(); a != 1 || b != 1 {
		t.Errorf("texts sent: %d and %d, want 1 and 1", a, b)
	}
	h.close()
	h.follow(first)
	if h.stop != nil {
		t.Error("the helper started again after Fipni closed it")
	}
}

// slowPages are the pages of an install, but saving what the model answered waits
// until it is let go.
type slowPages struct {
	ai.Pages
	saving chan struct{} // gets one when a save begins
	letGo  chan struct{}
}

func (p slowPages) SaveAIVector(v store.AIVector) error {
	p.saving <- struct{}{}
	<-p.letGo
	return p.Pages.SaveAIVector(v)
}

// Turning the helper off, or moving it to another model, waits until its worker
// has finished what it is writing, so that two never write at once and none writes
// after the store is closed.
func TestAIHelperWaitsForItsWorker(t *testing.T) {
	in := newInstall(t)
	model, _ := countingModel(t)
	if _, err := in.service.Create("alice", newPage("one")); err != nil {
		t.Fatal(err)
	}
	pages := slowPages{in.store, make(chan struct{}, 10), make(chan struct{})}
	h := &aiHelper{ctx: context.Background(), service: in.service, pages: pages, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h.follow(model)
	select {
	case <-pages.saving:
	case <-time.After(10 * time.Second):
		t.Fatal("the worker saved nothing, so nothing was tested")
	}
	off := make(chan struct{})
	go func() { h.follow(config.Default()); close(off) }()
	select {
	case <-off:
		t.Error("the helper is off while its worker still writes")
	case <-time.After(100 * time.Millisecond):
	}
	close(pages.letGo)
	select {
	case <-off:
	case <-time.After(10 * time.Second):
		t.Fatal("the helper does not turn off")
	}
	h.close()
}
