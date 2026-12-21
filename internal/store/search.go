package store

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"github.com/fipni-app/fipni/internal/i18n"
)

const (
	maxTags        = 20
	maxTagBytes    = 50
	maxSearchWords = 20
)

// NormalizeTags tidies a list of tags: small letters, no repeats, sorted. A tag
// may use letters, digits, '-', '_' and '.'.
func NormalizeTags(tags []string) ([]string, error) {
	out := []string{}
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		ok := tag != "" && len(tag) <= maxTagBytes && !strings.ContainsFunc(tag, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.'
		})
		if !ok {
			return nil, i18n.Err("err_bad_tag", ErrInvalidTag, tag, maxTagBytes)
		}
		out = append(out, tag)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > maxTags {
		return nil, i18n.Err("err_too_many_tags", ErrInvalidTag, maxTags)
	}
	return out, nil
}

// savedCopy reads the copy Fipni saved of a page's current version, and only if
// it is intact. The search index is built from these copies, never from page
// files, so text changed outside Fipni cannot get into search results.
func (s *Store) savedCopy(r Record) (header, string, bool) {
	data, found, err := readFile(s.root, revisionFile(r.ID, r.Revision))
	if err != nil || !found || fingerprint(data) != r.Hash {
		return header{}, "", false
	}
	h, content, err := decodePage(data)
	return h, content, err == nil
}

// SavedText returns the text of the page in use at a path as Fipni last saved
// it, whatever its file says now. inUse says whether a page is there at all.
func (s *Store) SavedText(pagePath string) (text string, inUse bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.live(pagePath)
	if err != nil {
		return "", false, err
	}
	_, text, ok := s.savedCopy(r)
	if !ok {
		return "", true, ErrOutsideChange
	}
	return text, true, nil
}

// SavedVersion returns the text that Fipni saved for the very version a record is
// about, whatever happened to the page or its file since the record was read.
// ok is false when that copy is damaged, or was redacted meanwhile.
func (s *Store) SavedVersion(r Record) (text string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, text, ok = s.savedCopy(r)
	return text, ok
}

// unindexed lists the pages in use that are not in the search index: after
// upgrading from a version without search, or after fipni reindex, for
// example. A page with an unfinished change is passed over: nothing is built
// from it until a person settles the change, which indexes it again.
func (s *Store) unindexed() ([]Record, error) {
	return s.many("deleted_at = '' AND id NOT IN (SELECT id FROM search) AND id NOT IN (SELECT page_id FROM intents)")
}

// syncIndex adds missing pages to the search index. A page whose saved copy is
// damaged, or that has an unfinished change, is left out; Check reports it.
func (s *Store) syncIndex() error {
	missing, err := s.unindexed()
	if err != nil {
		return err
	}
	for _, r := range missing {
		h, _, ok := s.savedCopy(r)
		if !ok {
			continue
		}
		// The saved copy is the authority on a page's tags.
		if r.Tags, err = NormalizeTags(h.Tags); err != nil {
			r.Tags = []string{}
		}
		if err := s.put(r, nil, 0, "", false); err != nil {
			return err
		}
	}
	return nil
}

// SearchQuery says what to look for. Empty fields do not filter.
type SearchQuery struct {
	Text   string
	Folder string // only pages inside this folder
	Tag    string // only pages with this tag
	Limit  int
}

// Hit is one search result.
type Hit struct {
	Record
	Snippet string // the words around a match, marked with **
}

// SearchResult holds the matches, best first.
type SearchResult struct {
	Hits []Hit
	// Partial means no page had every word, so these have at least one.
	Partial bool
}

// words splits search text into plain words. Everything else is dropped, so
// nothing a caller types can be read as search-engine commands.
func words(text string) []string {
	out := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
	return out[:min(len(out), maxSearchWords)]
}

// Search finds pages that are not in the trash.
func (s *Store) Search(q SearchQuery) (SearchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	none := SearchResult{Hits: []Hit{}}
	terms := words(q.Text)
	if q.Text != "" && len(terms) == 0 {
		return none, nil
	}
	for i, w := range terms {
		terms[i] = `"` + w + `"*` // quoted: a plain word; *: also longer words
	}
	hits, err := s.query(q, strings.Join(terms, " AND "))
	if err != nil || len(hits) > 0 || len(terms) < 2 {
		return SearchResult{Hits: hits}, err
	}
	hits, err = s.query(q, strings.Join(terms, " OR "))
	return SearchResult{Hits: hits, Partial: len(hits) > 0}, err
}

func (s *Store) query(q SearchQuery, match string) ([]Hit, error) {
	selected := "p." + strings.ReplaceAll(columns, ", ", ", p.")
	var sql string
	var args []any
	if match != "" {
		sql = "SELECT " + selected + ", " + snippetSQL +
			" FROM search JOIN pages p ON p.id = search.id WHERE search MATCH ? AND p.deleted_at = ''"
		args = append(args, match)
	} else {
		sql = "SELECT " + selected + ", '' FROM pages p WHERE p.deleted_at = ''"
	}
	if q.Folder != "" {
		sql += " AND substr(p.path, 1, length(?)) = ?"
		args = append(args, q.Folder+"/", q.Folder+"/")
	}
	if q.Tag != "" {
		sql += " AND EXISTS (SELECT 1 FROM json_each(p.tags) WHERE value = ?)"
		args = append(args, q.Tag)
	}
	if match != "" {
		// A match in the title counts most, then tags, then the text.
		sql += " ORDER BY bm25(search, 0, 10, 5, 1), p.path"
	} else {
		sql += " ORDER BY p.path"
	}
	sql += " LIMIT ?"
	args = append(args, q.Limit)

	rows, err := s.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := []Hit{}
	for rows.Next() {
		var h Hit
		h.Record, err = scanRecord(rows, &h.Snippet)
		if err != nil {
			return nil, err
		}
		h.Snippet = markSnippet(h.Snippet)
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

func encodeTags(tags []string) (string, error) {
	if tags == nil {
		tags = []string{}
	}
	data, err := json.Marshal(tags)
	return string(data), err
}

// PageText is a page in use with the text Fipni saved for its current version.
type PageText struct {
	Record
	Content string
}

// Texts returns every page in use with its text, read from the search index,
// which holds Fipni's saved copies (never page files). A page whose saved copy
// is damaged is not in the index, so it is left out; Check reports it.
func (s *Store) Texts() ([]PageText, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Access.Texts()
}

// Texts is Store.Texts for the commands that open only the database, so they
// work while the server runs. It reads without a transaction: those take the
// write lock here, and a read must not hold the server up. A page made between
// the two reads has no text yet, and is left out.
func (a *Access) Texts() ([]PageText, error) {
	rows, err := a.db.Query("SELECT " + columns + " FROM pages WHERE deleted_at = '' ORDER BY path, id")
	if err != nil {
		return nil, err
	}
	var records []Record
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		records = append(records, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.db.Query("SELECT id, body FROM search")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bodies := map[string]string{}
	for rows.Next() {
		var id, body string
		if err := rows.Scan(&id, &body); err != nil {
			return nil, err
		}
		bodies[id] = body
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]PageText, 0, len(records))
	for _, r := range records {
		if body, ok := bodies[r.ID]; ok {
			out = append(out, PageText{r, body})
		}
	}
	return out, nil
}
