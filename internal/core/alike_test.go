package core

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// saveChunks gives a page made-up chunks, and the average of them as its own
// numbers, as the worker does.
func (s *Service) saveChunks(t *testing.T, path string, whole []float32, chunks ...[]float32) store.Record {
	t.Helper()
	r, err := s.Create("alice", NewPage{Path: path, Title: path})
	if err != nil {
		t.Fatal(err)
	}
	v := store.AIVector{PageID: r.ID, Hash: r.Hash, Model: s.ai.Load().Model(), Numbers: whole, Characters: 1}
	for _, numbers := range chunks {
		v.Chunks = append(v.Chunks, store.AIChunk{HeadingAt: -1, Numbers: numbers})
	}
	if err := s.store.SaveAIVector(v); err != nil {
		t.Fatal(err)
	}
	return r.Record
}

// Two long pages whose averages are the same are near copies only if their
// chunks are alike too; the order of the chunks does not matter, and a page
// that is only a part of another is no copy of it. The maintainer's choice of
// 2026-12-18: the average picks, the chunks decide.
func TestNearCopiesAreConfirmedChunkByChunk(t *testing.T) {
	model, _ := fakeModel(t, nil)
	s, _ := withAI(t, model.URL)
	s.joinAll(t, "alice")
	middle := []float32{0.70710677, 0.70710677, 0, 0}
	x, y := []float32{1, 0, 0, 0}, []float32{0, 1, 0, 0}
	s.saveChunks(t, "a/long", middle, x, y)
	s.saveChunks(t, "b/copy-in-another-order", middle, y, x)
	s.saveChunks(t, "c/same-average-only", middle, []float32{0.70710677, 0.70710677, 0, 0})
	// Every chunk of this one is in a/long, but not the other way round.
	s.saveChunks(t, "d/part-of-it", middle, x)
	// Alike chunk by chunk, but the averages are far apart: never picked.
	s.saveChunks(t, "e/not-picked", []float32{0, 0, 1, 0}, x, y)

	r, err := s.PersonTidy(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.NearCopies) != 1 || r.NearCopies[0].A.Path != "a/long" || r.NearCopies[0].B.Path != "b/copy-in-another-order" ||
		!r.NearCopies[0].ByMeaning || r.NearCopies[0].Meaning != 1 {
		t.Errorf("near copies: %+v", r.NearCopies)
	}
}

// A pair with a page the check does not have, such as one whose file cannot be
// read now, is left out, and is never taken for another page.
func TestAlikePairsOfPagesNotRead(t *testing.T) {
	page := func(id string) store.Page {
		return store.Page{Record: store.Record{ID: id, Path: id, Title: id}}
	}
	got := nearCopies([]store.Page{page("a"), page("b")}, []alikePair{{"gone", "b", 1}, {"b", "gone", 1}}, newSwaps(nil))
	if len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestChunkSimilarity(t *testing.T) {
	x, y, nearX := []float32{1, 0}, []float32{0, 1}, []float32{0.8, 0.6}
	for _, c := range []struct {
		name string
		a, b [][]float32
		want float64
	}{
		{"one chunk each: simply theirs", [][]float32{x}, [][]float32{nearX}, 0.8},
		{"the same, in another order", [][]float32{x, y}, [][]float32{y, x}, 1},
		// From a: 1 and 0.6; from b: 1.
		{"the lower of the two ways", [][]float32{x, y}, [][]float32{x}, 0.5},
		// From a: 0.8 and 1; from b: 0.8 and 1.
		{"each with its closest", [][]float32{x, y}, [][]float32{nearX, y}, 0.9},
		{"no chunks", nil, [][]float32{x}, 0},
		{"below zero", [][]float32{{-1, 0}}, [][]float32{x}, -1},
		// From a: -1 and 1; from b: 1.
		{"one chunk the opposite", [][]float32{{-1, 0}, x}, [][]float32{x}, 0},
	} {
		if got := chunkSimilarity(c.a, c.b); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if got := chunkSimilarity(c.b, c.a); got != c.want {
			t.Errorf("%s, the other way round: %v, want %v", c.name, got, c.want)
		}
	}
}

// A near copy by meaning that the person dismissed before pages were cut into
// chunks stays dismissed once the upgrade has run and the pages are done
// again: a dismissal is made of the pages, never of the numbers.
func TestADismissalSurvivesTheUpgradeToChunks(t *testing.T) {
	model, _ := fakeModel(t, nil)
	dir := t.TempDir()
	settings := config.Default()
	settings.ApprovalFor, settings.BrakeWindow = config.ApprovalNothing, "off"
	settings.AIURL, settings.AIModel = model.URL, "fake-embed"
	open := func() (*store.Store, *Service, *ai.Worker) {
		t.Helper()
		st, err := store.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		s, client := New(st, settings), ai.New(settings)
		s.UseAI(client)
		return st, s, &ai.Worker{Client: client, Pages: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	}
	byMeaning := func(st *store.Store) (codes []string, dismissed int) {
		t.Helper()
		r, err := PersonTidyOf(st.Access, dir, settings, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range r.NearCopies {
			if n.ByMeaning && !n.ByWords {
				codes = append(codes, n.Code())
			}
		}
		return codes, r.Dismissed
	}

	st, s, worker := open()
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "a", "A backup is kept.")
	s.mustCreate(t, "alice", "b", "Where do I find the backup?")
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	codes, _ := byMeaning(st)
	if len(codes) != 1 {
		t.Fatalf("near copies by meaning: %v", codes)
	}
	if _, err := dismissOne(st.Access, dir, settings, codes[0], time.Now()); err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Back to the layout before migration 18.
	old, err := os.ReadFile("../store/migrations/0015_ai.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; DROP TABLE ai_vectors; " + string(old) + "; PRAGMA user_version = 17")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}

	st, _, worker = open()
	if codes, dismissed := byMeaning(st); len(codes) != 0 || dismissed != 0 {
		t.Errorf("before the pages are done again: %v, %d dismissed", codes, dismissed)
	}
	if _, err := worker.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if codes, dismissed := byMeaning(st); len(codes) != 0 || dismissed != 1 {
		t.Errorf("after: %v shown, %d dismissed", codes, dismissed)
	}
	if back, err := undismissOne(st.Access, codes[0]); err != nil || back.Kind != TidyNearCopy {
		t.Errorf("undismiss: %+v, %v", back, err)
	}
	if shown, _ := byMeaning(st); !slices.Equal(shown, codes) {
		t.Errorf("after undismissing: %v, want %v", shown, codes)
	}
}
