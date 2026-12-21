package store

import (
	"encoding/binary"
	"math"
)

// The AI helper's numbers for pages (M11). They are made from the pages and
// can always be made again, so nothing here is ever the only copy of
// anything. A row counts only while its page is in use, the page file still
// has the fingerprint it had when it was read, and the model is the one in
// use: any change to the page, a move to the trash, or a new model makes the
// page wait to be done again.
//
// Each page is cut into pieces ("chunks"), each with its own numbers, so that
// all of a page counts. The page's own row holds their average. Only positions
// in the page are kept, never its words, so "fipni redact" has nothing to clean
// here.

// AIWaiting is a page whose numbers are missing or out of date.
type AIWaiting struct {
	ID, Path string
}

// AIChunk is one piece of a page, and the numbers made from it.
type AIChunk struct {
	// Start and End are where the chunk's own text is in the page's text, in
	// bytes. HeadingAt is where its nearest heading starts; -1 means none.
	Start, End, HeadingAt int
	Numbers               []float32 // of length 1
}

// AIVector is the numbers made from one page.
type AIVector struct {
	PageID string
	Path   string // filled in when read; not saved
	Hash   string // the page file's fingerprint when its text was read
	Model  string
	// Numbers stands for the whole page: the average of its chunks' numbers,
	// of length 1.
	Numbers []float32
	// Characters is how many characters the page's title and text have.
	Characters int
	// Chunks are the page's pieces, in order. AIVectors does not fill them in.
	Chunks []AIChunk
}

// AIState is how far the helper has got with the pages in use.
type AIState struct {
	Pages   int // pages in use
	Done    int // with up-to-date numbers from the model in use
	Waiting int // the rest
	// Chunks and Characters are how many the pages done have, in all.
	Chunks, Characters int
}

// aiCurrent is the condition for a row that still counts, for the model given
// as the query's first argument.
const aiCurrent = `v.page_id = p.id AND v.hash = p.hash AND v.model = ? AND p.deleted_at = ''`

// AIWaiting lists up to limit pages in use whose numbers from model are
// missing or out of date, the most recently changed first.
func (s *Store) AIWaiting(model string, limit int) ([]AIWaiting, error) {
	rows, err := s.db.Query(`SELECT p.id, p.path FROM pages p
		WHERE p.deleted_at = '' AND NOT EXISTS (SELECT 1 FROM ai_vectors v WHERE `+aiCurrent+`)
		ORDER BY p.updated DESC, p.id LIMIT ?`, model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var waiting []AIWaiting
	for rows.Next() {
		var w AIWaiting
		if err := rows.Scan(&w.ID, &w.Path); err != nil {
			return nil, err
		}
		waiting = append(waiting, w)
	}
	return waiting, rows.Err()
}

// AIPage reads the page in use with this ID, as Get reads one by path.
func (s *Store) AIPage(id string) (Page, error) {
	s.mu.Lock()
	r, err := s.byID(id)
	s.mu.Unlock()
	if err != nil {
		return Page{}, err
	}
	// A trashed page is not found: no page in use has its path, or another
	// one has (checked below).
	p, err := s.Get(r.Path)
	if err == nil && p.ID != id {
		// Moved between the two reads: try again later.
		return Page{}, ErrNotFound
	}
	return p, err
}

// SaveAIVector keeps the numbers for a page and its chunks, replacing all the
// older ones. It is one transaction: if Fipni stops half way, the older numbers
// are all still there, and the page still waits.
func (s *Store) SaveAIVector(v AIVector) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The page may have had more chunks before than it has now.
	if _, err := tx.Exec(`DELETE FROM ai_chunks WHERE page_id = ?`, v.PageID); err != nil {
		return err
	}
	for i, c := range v.Chunks {
		if _, err := tx.Exec(`INSERT INTO ai_chunks (page_id, chunk_index, start_at, end_at, heading_at, numbers)
			VALUES (?, ?, ?, ?, ?, ?)`, v.PageID, i, c.Start, c.End, c.HeadingAt, numbersToBlob(c.Numbers)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO ai_vectors (page_id, hash, model, numbers, chunks, characters, made)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, v.PageID, v.Hash, v.Model, numbersToBlob(v.Numbers), len(v.Chunks), v.Characters,
		s.now().UnixNano()); err != nil {
		return err
	}
	return tx.Commit()
}

// AIForget deletes the numbers of pages no longer in use (trashed, or gone),
// with their chunks, and returns how many pages that was.
func (s *Store) AIForget() (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`DELETE FROM ai_vectors
		WHERE page_id NOT IN (SELECT id FROM pages WHERE deleted_at = '')`)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		// The worker asks every few seconds. Chunks are saved with their
		// page's row, so with no row to delete there are none to look for.
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM ai_chunks WHERE page_id NOT IN (SELECT page_id FROM ai_vectors)`); err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// numbersToBlob and blobToNumbers are how numbers are kept in the database:
// 32 bits each, little-endian.
func numbersToBlob(numbers []float32) []byte {
	blob := make([]byte, 4*len(numbers))
	for i, x := range numbers {
		binary.LittleEndian.PutUint32(blob[4*i:], math.Float32bits(x))
	}
	return blob
}

func blobToNumbers(blob []byte) []float32 {
	numbers := make([]float32, len(blob)/4)
	for i := range numbers {
		numbers[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[4*i:]))
	}
	return numbers
}

// AIVectors returns the whole-page numbers of every page that still count for
// model. It reads only the database, so "fipni tidy" can use it while the server runs.
func (a *Access) AIVectors(model string) ([]AIVector, error) {
	rows, err := a.db.Query(`SELECT v.page_id, p.path, v.hash, v.numbers, v.characters
		FROM ai_vectors v JOIN pages p ON `+aiCurrent+` ORDER BY p.path`, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []AIVector
	for rows.Next() {
		v := AIVector{Model: model}
		var blob []byte
		if err := rows.Scan(&v.PageID, &v.Path, &v.Hash, &blob, &v.Characters); err != nil {
			return nil, err
		}
		if len(blob)%4 != 0 {
			continue // not written by SaveAIVector: made again later
		}
		v.Numbers = blobToNumbers(blob)
		all = append(all, v)
	}
	return all, rows.Err()
}

// AIChunks calls see with each chunk, and its page's ID, of every page whose
// numbers still count for model: a page's chunks one after another, in order.
// They are never all in memory, as there may be many times more of them than
// pages. see must not ask the database for anything: there is one connection,
// and this holds it. Like AIVectors it reads only the database.
func (a *Access) AIChunks(model string, see func(pageID string, c AIChunk)) error {
	rows, err := a.db.Query(`SELECT c.page_id, c.start_at, c.end_at, c.heading_at, c.numbers
		FROM ai_chunks c JOIN ai_vectors v ON v.page_id = c.page_id JOIN pages p ON `+aiCurrent+`
		ORDER BY c.page_id, c.chunk_index`, model)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var c AIChunk
		var blob []byte
		if err := rows.Scan(&id, &c.Start, &c.End, &c.HeadingAt, &blob); err != nil {
			return err
		}
		c.Numbers = blobToNumbers(blob)
		see(id, c)
	}
	return rows.Err()
}

// AIState says how many pages in use have numbers from model, and how many
// chunks and characters those are. It reads only the database, as AIVectors.
func (a *Access) AIState(model string) (AIState, error) {
	var state AIState
	if err := a.db.QueryRow(`SELECT count(*) FROM pages WHERE deleted_at = ''`).Scan(&state.Pages); err != nil {
		return state, err
	}
	err := a.db.QueryRow(`SELECT count(*), coalesce(sum(v.chunks), 0), coalesce(sum(v.characters), 0)
		FROM ai_vectors v JOIN pages p ON `+aiCurrent, model).Scan(&state.Done, &state.Chunks, &state.Characters)
	state.Waiting = state.Pages - state.Done
	return state, err
}
