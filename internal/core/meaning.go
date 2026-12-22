package core

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// meaningTimeout is how long a search waits for the model to turn its words
// into numbers. A search must stay quick: if the model is slow (loading, say),
// the words' results come back alone, with a note. A variable so that a test
// can shorten it.
var meaningTimeout = 10 * time.Second

// UseAI turns on search by meaning (M11): only when the person set ai_url,
// so client is nil otherwise and nothing changes. It can be called again while
// Fipni runs: nil turns it off.
func (s *Service) UseAI(client *ai.Client) { s.ai.Store(client) }

// SearchResult is what a search found: by words, exactly as without the
// helper, and, when the helper is on and words were given, by meaning.
type SearchResult struct {
	store.SearchResult
	// ByMeaning is nil when the helper is off or no words were given, and
	// empty when it ran and found nothing.
	ByMeaning []MeaningHit
	// MeaningNote says why ByMeaning is missing pages: the model could not be
	// asked, or some pages are not counted yet. Nil when there is nothing to
	// say.
	MeaningNote error
	// MeaningFailed is true when the search by meaning did not run at all, so
	// an empty ByMeaning says nothing about which pages are close.
	MeaningFailed bool
	// Replaced says which of the pages in both lists no longer hold, by page
	// ID. A snippet alone would not show it.
	Replaced map[string]*Replaced
}

// MeaningHit is a page close in meaning to the search's words: as close as the
// closest of its chunks. A page is found once, however many of its chunks are
// close.
type MeaningHit struct {
	store.Record
	// Similarity is from -1 to 1, higher is closer, rounded to 3 places.
	// It compares pages within one search; it is not a percentage.
	Similarity float64
	// Heading is the nearest heading of the closest chunk, and Snippet how
	// that chunk starts: not the very sentence, as the numbers do not say
	// which it is. Both are empty when the page changed meanwhile, and either
	// is when there is none.
	Heading, Snippet string
}

// maxMeaningSnippet is the most characters of a snippet, and of its heading.
const maxMeaningSnippet = 200

// closestChunk is the chunk of a page closest to a search.
type closestChunk struct {
	similarity float32
	chunk      store.AIChunk
}

// byMeaning ranks the pages in use that have numbers by how close they are
// to the words, inside the folder and tag asked for. It never fails the
// search: anything that goes wrong becomes the note.
func (s *Service) byMeaning(client *ai.Client, q store.SearchQuery) (hits []MeaningHit, failed bool, note error) {
	hits = []MeaningHit{}
	ctx, cancel := context.WithTimeout(context.Background(), meaningTimeout)
	defer cancel()
	query, err := client.Query(ctx, q.Text)
	if err != nil {
		return hits, true, i18n.Err("note_meaning_failed", err)
	}
	// The pages are read before the chunks: a page that changes in between
	// then no longer has the fingerprint read here, so showChunk cuts nothing
	// from its new text by the places of the old.
	pages, err := s.store.List()
	if err != nil {
		return hits, true, i18n.Err("note_meaning_failed", err)
	}
	closest := map[string]closestChunk{}
	err = s.store.AIChunks(client.Model(), func(id string, c store.AIChunk) {
		similarity := ai.Similarity(query, c.Numbers)
		if best, found := closest[id]; !found || similarity > best.similarity {
			c.Numbers = nil // no longer needed
			closest[id] = closestChunk{similarity, c}
		}
	})
	if err != nil {
		return hits, true, i18n.Err("note_meaning_failed", err)
	}
	waiting := 0
	for _, r := range pages {
		best, found := closest[r.ID]
		if !found {
			waiting++
			continue
		}
		if q.Folder != "" && !strings.HasPrefix(r.Path, q.Folder+"/") {
			continue
		}
		if q.Tag != "" && !slices.Contains(r.Tags, q.Tag) {
			continue
		}
		hits = append(hits, MeaningHit{Record: r, Similarity: toThousandths(best.similarity)})
	}
	slices.SortFunc(hits, func(a, b MeaningHit) int {
		return cmp.Or(cmp.Compare(b.Similarity, a.Similarity), strings.Compare(a.Path, b.Path))
	})
	hits = hits[:min(len(hits), q.Limit)]
	for i := range hits {
		s.showChunk(&hits[i], closest[hits[i].ID].chunk)
	}
	if waiting > 0 {
		return hits, false, i18n.Err("note_meaning_waiting", waiting)
	}
	return hits, false, nil
}

// showChunk fills in a hit's heading and snippet from the page as it is now.
// The database keeps only where a chunk is, never its words, so "fipni redact"
// leaves none behind. If the page is no longer the one the chunk was cut from,
// the hit stays without them.
func (s *Service) showChunk(h *MeaningHit, c store.AIChunk) {
	page, err := s.store.Get(h.Path)
	if err != nil || page.ID != h.ID || page.Hash != h.Hash || page.ChangedOutside ||
		c.Start < 0 || c.Start > c.End || c.End > len(page.Content) || c.HeadingAt >= c.End {
		return
	}
	own := page.Content[c.Start:c.End]
	if c.HeadingAt >= 0 {
		h.Heading = oneLine(ai.HeadingText(page.Content, c.HeadingAt))
		if c.HeadingAt >= c.Start {
			// The chunk starts with its heading, which is not said twice; nor
			// is the line of "=" or "-" that a heading may have under it.
			_, own, _ = strings.Cut(page.Content[c.HeadingAt:c.End], "\n")
			under, rest, _ := strings.Cut(own, "\n")
			if strings.Trim(under, "= \t\r") == "" || strings.Trim(under, "- \t\r") == "" {
				own = rest
			}
		}
	}
	h.Snippet = oneLine(own)
}

// oneLine is the start of a text, on one line.
func oneLine(text string) string {
	return cut(strings.Join(strings.Fields(text), " "), maxMeaningSnippet)
}

// AIHealth is the AI helper's part of the health page.
type AIHealth struct {
	On             bool
	Address, Model string
	Prefixed       bool
	MaxText        int // the most characters of one chunk
	EnoughTokens   int // what a model has to read at once to read any chunk whole
	State          store.AIState
	// Status is what the worker did since Fipni started; zero if there is no
	// worker (fipni serve always has one when the helper is on).
	Status ai.Status
	// AlikeAt is the similarity from which the tidy-up check lists two
	// pages as near copies by meaning (M12: they used to have a table of
	// their own here).
	AlikeAt float64
}

// UseAIStatus lets the health page show what the background worker did.
func (s *Service) UseAIStatus(status func() ai.Status) { s.aiStatus.Store(&status) }

// aiHealth gathers the helper's part of the health page. Its pairs of pages
// that look alike are in the tidy-up check's near copies (tidy.go).
func (s *Service) aiHealth() (AIHealth, error) {
	client := s.ai.Load()
	h := AIHealth{On: client != nil, MaxText: ai.MaxText, EnoughTokens: ai.EnoughTokens, AlikeAt: AlikeAt}
	if client == nil {
		return h, nil
	}
	h.Address, h.Model, h.Prefixed = client.Address(), client.Name(), client.Prefixed()
	if status := s.aiStatus.Load(); status != nil {
		h.Status = (*status)()
	}
	var err error
	h.State, err = s.store.AIState(client.Model())
	return h, err
}
