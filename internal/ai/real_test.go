package ai

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
)

// TestRealServer runs only when FIPNI_REAL_AI_URL and FIPNI_REAL_AI_MODEL name a
// real model server, such as LM Studio on this computer:
//
//	FIPNI_REAL_AI_URL=http://127.0.0.1:1234 \
//	FIPNI_REAL_AI_MODEL=text-embedding-nomic-embed-text-v1.5@q8_0 \
//	go test -count=1 -v -run TestRealServer ./internal/ai/
//
// It sends only the made-up texts below.
func TestRealServer(t *testing.T) {
	address, model := os.Getenv("FIPNI_REAL_AI_URL"), os.Getenv("FIPNI_REAL_AI_MODEL")
	if address == "" || model == "" {
		t.Skip("no real model server named (FIPNI_REAL_AI_URL, FIPNI_REAL_AI_MODEL)")
	}
	settings := config.Config{AIURL: address, AIModel: model}
	if err := settings.CheckAI(); err != nil {
		t.Fatal(err)
	}
	c := New(settings)
	ctx := context.Background()
	pages := []string{
		"Re-running the nightly copy: stop the timer, run the job by hand, check the archive.",
		"Restart the web server after changing its certificate.",
		"A recipe for pancakes with flour, eggs and milk.",
	}
	lists, err := c.Documents(ctx, pages)
	if err != nil {
		t.Fatal(err)
	}
	query, err := c.Query(ctx, "how do I restart the backup")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("model %s, %d numbers per text", c.Model(), len(query))
	for i, page := range pages {
		t.Logf("%.3f  %s", Similarity(query, lists[i]), page)
	}
	if Similarity(query, lists[2]) >= Similarity(query, lists[0]) {
		t.Error("the pancake recipe is as close as the backup page")
	}

	tokens, answered := c.ModelReads(ctx)
	t.Logf("the model reads %d tokens at once (0: not said; answered: %v)", tokens, answered)

	// A name the server does not have is refused, not answered with the
	// loaded model's numbers.
	wrong := New(config.Config{AIURL: address, AIModel: model + "-not-there"})
	if _, err := wrong.Query(ctx, "test"); err == nil {
		t.Error("a model the server does not have was accepted")
	} else {
		t.Logf("wrong model: %v", err)
	}

	// The longest text Fipni sends is read to its end.
	long := strings.Repeat("The nightly backup keeps fourteen archives. ", MaxText/44)
	if _, err := c.Documents(ctx, []string{long}); err != nil {
		t.Errorf("a text of %d characters: %v", len(long), err)
	}

	// The worker, with a throwaway store of made-up pages: every page is
	// done, and the long one, about 22,400 characters, in several chunks.
	s, _ := newStore(t)
	for i, page := range pages {
		create(t, s, "test/page-"+string(rune('a'+i)), "Test page", page)
	}
	create(t, s, "test/long", "A long test page", strings.Repeat("Words about the nightly backup. ", 700))
	w := &Worker{Client: c, Pages: s, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := s.AIState(c.Model())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("worker: %d pages, %d done, %d waiting, %d chunks, %d characters", st.Pages, st.Done, st.Waiting, st.Chunks, st.Characters)
	if st.Done != 4 || st.Chunks < 3+6 {
		t.Errorf("state: %+v", st)
	}
}
