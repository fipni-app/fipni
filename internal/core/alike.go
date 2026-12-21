package core

import (
	"math"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/store"
)

// AlikeAt is the similarity from which two pages are listed as looking alike.
// Measured with nomic-embed-text in LM Studio: near
// copies scored 0.97 and more; the same fact in other words 0.79, no higher
// than two pages that only share a template (0.78), so those are not
// listed: they cannot be told apart.
//
// Long pages are cut into chunks, and the average of a page's chunks says only
// what it is about in general: two different long pages on one subject came
// out at up to 0.971. So the average only picks the pairs worth a look, and a
// pair counts when its chunks are alike too. Chunk by chunk, different pages
// came out at 0.892 at most, and edited copies at 0.901 at least, but for two
// copies that each lacked other parts of the page, at 0.899
// (measured). The maintainer's choice, 2026-12-18.
const AlikeAt = 0.9

// alikePair is two pages, by their IDs, that look alike to the AI helper.
type alikePair struct {
	a, b       string
	similarity float64 // chunk by chunk; for pages of one chunk, simply theirs
}

// readAlike fills in the AI helper's part of what the check works on: the
// pairs of pages that look alike, and how many pages it has not counted yet.
// The server's check and the person's command both use it, so they cannot
// differ. It reads only the database, and never calls the model.
func (in *tidyInput) readAlike(a *store.Access, model string) error {
	in.aiOn = true
	vectors, err := a.AIVectors(model)
	if err != nil {
		return err
	}
	state, err := a.AIState(model)
	if err != nil {
		return err
	}
	in.aiWaiting = state.Waiting

	// First the quick look, at one list of numbers for each page.
	picked := pickAlike(vectors)
	if len(picked) == 0 {
		return nil
	}
	// Then chunk by chunk, with the chunks of the pages picked only.
	chunks := map[string][][]float32{}
	for _, two := range picked {
		chunks[two.a], chunks[two.b] = nil, nil
	}
	err = a.AIChunks(model, func(id string, c store.AIChunk) {
		if _, wanted := chunks[id]; wanted {
			chunks[id] = append(chunks[id], c.Numbers)
		}
	})
	if err != nil {
		return err
	}
	for _, two := range picked {
		if two.similarity = chunkSimilarity(chunks[two.a], chunks[two.b]); two.similarity >= AlikeAt {
			in.alike = append(in.alike, two)
		}
	}
	return nil
}

// pickAlike lists the pairs of pages whose averages are at AlikeAt or more, in
// no particular order: nearCopies sorts them with the others. It compares
// every pair, so it grows with the square of the pages: about a million
// comparisons for 1,400 pages, well under a second.
func pickAlike(vectors []store.AIVector) []alikePair {
	var out []alikePair
	for i := range vectors {
		for j := i + 1; j < len(vectors); j++ {
			if similarity := toThousandths(ai.Similarity(vectors[i].Numbers, vectors[j].Numbers)); similarity >= AlikeAt {
				out = append(out, alikePair{vectors[i].PageID, vectors[j].PageID, similarity})
			}
		}
	}
	return out
}

// chunkSimilarity compares two pages chunk by chunk: for each chunk of one,
// its closest chunk in the other, and the average of those; then the same the
// other way round. The lower of the two counts, so a short page that is only a
// part of a long one is no copy of it. Pages of one chunk each come out as
// their own similarity. 0 when a page has no chunks.
func chunkSimilarity(a, b [][]float32) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	closestToA, closestToB := make([]float32, len(a)), make([]float32, len(b))
	for i := range a {
		for j := range b {
			similarity := ai.Similarity(a[i], b[j])
			if j == 0 || similarity > closestToA[i] {
				closestToA[i] = similarity
			}
			if i == 0 || similarity > closestToB[j] {
				closestToB[j] = similarity
			}
		}
	}
	return toThousandths(min(mean(closestToA), mean(closestToB)))
}

func mean(list []float32) float32 {
	var sum float64
	for _, x := range list {
		sum += float64(x)
	}
	return float32(sum / float64(len(list)))
}

// toThousandths rounds a similarity to 3 places, as it is shown.
func toThousandths(similarity float32) float64 {
	return math.Round(float64(similarity)*1000) / 1000
}
