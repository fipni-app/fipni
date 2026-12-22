package core

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/store"
)

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 100
	maxSearchBytes     = 500
	maxIndexPages      = 500
)

// Search finds pages by words, folder, tag or any mix of them. When the AI
// helper is on and words were given, it also ranks pages by meaning.
func (s *Service) Search(who string, q store.SearchQuery) (SearchResult, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return SearchResult{}, err
	}
	return s.search(q)
}

// PersonSearch is Search for the signed-in person on the web page. It skips
// the check on an agent's rights: the person is not an agent, and no agent
// door leads here. It only reads.
func (s *Service) PersonSearch(q store.SearchQuery) (SearchResult, error) {
	return s.search(q)
}

func (s *Service) search(q store.SearchQuery) (SearchResult, error) {
	var none SearchResult
	q.Text = strings.TrimSpace(q.Text)
	if q.Text == "" && q.Folder == "" && q.Tag == "" {
		return none, invalid("err_find_nothing")
	}
	if len(q.Text) > maxSearchBytes {
		return none, invalid("err_find_long")
	}
	if q.Folder != "" {
		if err := store.ValidPath(q.Folder); err != nil {
			return none, err
		}
	}
	if q.Tag != "" {
		tags, err := store.NormalizeTags([]string{q.Tag})
		if err != nil {
			return none, err
		}
		q.Tag = tags[0]
	}
	if q.Limit < 0 || q.Limit > maxSearchLimit {
		return none, invalid("err_limit_from", maxSearchLimit)
	}
	if q.Limit == 0 {
		q.Limit = defaultSearchLimit
	}
	words, err := s.store.Search(q)
	if err != nil {
		return SearchResult{SearchResult: words}, err
	}
	result := SearchResult{SearchResult: words}
	if client := s.ai.Load(); client != nil && q.Text != "" {
		result.ByMeaning, result.MeaningFailed, result.MeaningNote = s.byMeaning(client, q)
	}
	var found []store.Record
	for _, h := range result.Hits {
		found = append(found, h.Record)
	}
	for _, h := range result.ByMeaning {
		found = append(found, h.Record)
	}
	result.Replaced = s.replacedAmong(found)
	return result, nil
}

// TagCount is a tag and how many pages have it.
type TagCount struct {
	Tag   string `json:"tag"`
	Pages int    `json:"pages"`
}

func countTags(pages []store.Record) []TagCount {
	counts := map[string]int{}
	for _, p := range pages {
		for _, tag := range p.Tags {
			counts[tag]++
		}
	}
	out := []TagCount{}
	for _, tag := range slices.Sorted(maps.Keys(counts)) {
		out = append(out, TagCount{tag, counts[tag]})
	}
	return out
}

// Tags lists every tag in use.
func (s *Service) Tags(who string) ([]TagCount, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return nil, err
	}
	pages, err := s.store.List()
	if err != nil {
		return nil, err
	}
	return countTags(pages), nil
}

// Index is the automatic index: a Markdown overview of every page in a folder
// ("" for everything). It is made fresh each time, so it is never out of date.
// A very large one is cut short, and says so.
func (s *Service) Index(who, folder string) (string, error) {
	listing, err := s.List(who, folder, true)
	if err != nil {
		return "", err
	}
	pages := listing.Pages
	folderOf := func(r store.Record) string {
		if d := path.Dir(r.Path); d != "." {
			return d + "/"
		}
		return ""
	}
	slices.SortFunc(pages, func(a, b store.Record) int {
		return cmp.Or(strings.Compare(folderOf(a), folderOf(b)), strings.Compare(a.Path, b.Path))
	})
	inFolder := map[string]int{}
	for _, p := range pages {
		inFolder[folderOf(p)]++
	}

	var out strings.Builder
	fmt.Fprintf(&out, "# Index")
	if folder != "" {
		fmt.Fprintf(&out, " of %s/", folder)
	}
	fmt.Fprintf(&out, " (pages: %d)\n", len(pages))
	last := "\x00" // matches no folder
	for _, p := range pages[:min(len(pages), maxIndexPages)] {
		if f := folderOf(p); f != last {
			last = f
			fmt.Fprintf(&out, "\n## %s (%d)\n", cmp.Or(f, "(top level)"), inFolder[f])
		}
		fmt.Fprintf(&out, "- %s : %s", p.Path, p.Title)
		for _, tag := range p.Tags {
			fmt.Fprintf(&out, " #%s", tag)
		}
		out.WriteString("\n")
	}
	if hidden := len(pages) - maxIndexPages; hidden > 0 {
		fmt.Fprintf(&out, "\nNot shown: %d more pages. Ask for the index of one folder, or search.\n", hidden)
	}
	if tags := countTags(pages); len(tags) > 0 {
		out.WriteString("\n## Tags\n")
		for _, t := range tags {
			fmt.Fprintf(&out, "- #%s (%d)\n", t.Tag, t.Pages)
		}
	}
	return out.String(), nil
}
