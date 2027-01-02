package core

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// The person's own read-only views, for the web page (M9). They skip the
// check on an agent's rights because the person is not an agent, and no
// agent door leads here: only the web door does, for a browser with a session
// from "fipni web". Nothing here changes anything.

// PersonRead returns a page in use, or the page an old path leads to.
func (s *Service) PersonRead(pagePath string) (Result, error) {
	if err := store.ValidPath(pagePath); err != nil {
		return Result{}, err
	}
	return s.read(pagePath)
}

// PersonList shows one folder ("" is the top).
func (s *Service) PersonList(folder string) (Listing, error) { return s.list(folder, false) }

// PersonPages lists every page in use, for the web page's folder tree.
func (s *Service) PersonPages() ([]store.Record, error) {
	listing, err := s.list("", true)
	return listing.Pages, err
}

// PersonHistory lists a page's versions with who, when and why. It works for
// pages in the trash too.
func (s *Service) PersonHistory(id string) ([]store.Version, error) { return s.history(id) }

// PersonRevision reads one saved version of a page.
func (s *Service) PersonRevision(id string, n int) (store.Page, error) {
	return s.store.Revision(id, n)
}

// PersonMeter returns the token meter's counts for the last `days` days.
func (s *Service) PersonMeter(days int) ([]store.MeterDay, error) { return s.store.Meter(days) }

// PersonTodos lists to-dos and handoffs for the web page, newest first, and
// says how many match in all. Nothing here changes any to-do.
func (s *Service) PersonTodos(q store.TodoQuery) ([]TodoView, int, error) {
	if q.State != "" && q.State != store.TodoOpen && q.State != store.TodosClosed {
		return nil, 0, invalid("err_todo_state", store.TodoOpen, store.TodosClosed)
	}
	if q.Limit <= 0 || q.Limit > MaxTodoList {
		q.Limit = MaxTodoList
	}
	list, total, err := s.store.Todos(q)
	if err != nil {
		return nil, 0, err
	}
	out := make([]TodoView, 0, len(list))
	for _, t := range list {
		v, err := s.todoView(t)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, total, nil
}

// PersonTodo returns one to-do or handoff in full, with its note, reply and
// linked pages. Reading it never takes it or marks it done.
func (s *Service) PersonTodo(id int64) (TodoView, error) {
	t, err := s.store.Todo(id)
	if err != nil {
		return TodoView{}, err
	}
	return s.todoView(t)
}

// BrokenLink is a link in a page in use that leads nowhere: no page is at
// its path, and no page in use moved from there.
type BrokenLink struct {
	From store.Record
	To   string // the path linked to
}

// BrokenLinkFolder says how many broken links the pages of one top folder
// hold.
type BrokenLinkFolder struct {
	// Folder is the first part of those pages' paths, or "" for the pages
	// that are in no folder.
	Folder string
	Count  int
}

// OldSource is a page's source last checked longer ago than the person
// allows (source_max_age_days).
type OldSource struct {
	Page   store.Record
	Source store.Source
	Days   int // days since it was checked
}

// HealthReport is everything the health page shows.
type HealthReport struct {
	store.Health
	// Stops is what is paused now: the kill switch (no agent's name) and each
	// agent the runaway brake paused.
	Stops []store.Stop
	// The backup settings, so the page can say when backups are off.
	BackupEvery string
	BackupKeep  int
	// LogLines is how many lines the activity log has. Nothing is ever taken
	// out of it, so the person can see here how it grows.
	LogLines int
	// BrokenLinksTotal is how many links lead nowhere, and BrokenLinkFolders
	// how many of them are in the pages of each top folder, the folder with
	// the fewest first. BrokenLinks are the first maxTidy in that order of
	// folders, and within a folder by the path of the page they are in.
	BrokenLinks       []BrokenLink
	BrokenLinksTotal  int
	BrokenLinkFolders []BrokenLinkFolder
	// Tidy is the tidy-up check (M12): orphans, near copies (with the AI
	// helper's pairs that look alike), stale to-dos, old sources, missing
	// quotes and facts written twice, without the warnings the person
	// dismissed.
	Tidy TidyReport
	// AI is the optional AI helper's part (M11).
	AI AIHealth
	// Logins are the recent tries to log in to the web page, newest first:
	// the newest store.KeepLoginEvents, those that worked and those that
	// did not.
	Logins []store.LoginEvent
}

// PersonResume turns the kill switch off (an empty name), or lets one agent that
// the runaway brake paused go on, as "fipni resume" does. The activity log says so.
// seen is what the person saw paused, and since when. It fails with
// store.ErrNotStopped if that is not paused, with store.ErrOtherStop if it was
// paused again since, and with store.ErrWebSessionOver if what the person
// confirmed it with no longer holds.
func (s *Service) PersonResume(seen store.Stop, proof store.WebProof) error {
	return s.store.ResumeConfirmed(seen, proof)
}

// PersonHealth gathers the health page: the latest check and backups, the
// log's size, the recent web logins, the broken links, and the tidy-up check. Pages are read when
// asked, so it is never out of date. A page whose file Fipni can no longer read
// is left out of the tidy-up check: the check at startup reports it.
func (s *Service) PersonHealth(now time.Time) (HealthReport, error) {
	settings := s.Settings()
	r := HealthReport{BackupEvery: settings.BackupEvery, BackupKeep: settings.BackupKeep, BrokenLinks: []BrokenLink{}}
	var err error
	if r.Health, err = s.store.Health(); err != nil {
		return r, err
	}
	if r.Stops, err = s.store.Stops(); err != nil {
		return r, err
	}
	if r.LogLines, err = s.store.LogLines(); err != nil {
		return r, err
	}
	if r.Logins, err = s.store.LoginEvents(); err != nil {
		return r, err
	}
	pages, err := s.store.Texts()
	if err != nil {
		return r, err
	}
	inUse := map[string]bool{}
	for _, p := range pages {
		inUse[p.Path] = true
	}
	for _, p := range pages {
		for _, target := range links.Targets(p.Content) {
			if !inUse[target] && livePageFrom(s.store.Access, target) == "" {
				r.BrokenLinks = append(r.BrokenLinks, BrokenLink{From: p.Record, To: target})
			}
		}
	}
	r.BrokenLinkFolders = fewestFirst(r.BrokenLinks)
	// Like the tidy-up check's lists: at most maxTidy, with the total.
	r.BrokenLinksTotal, r.BrokenLinks = len(r.BrokenLinks), r.BrokenLinks[:min(len(r.BrokenLinks), maxTidy)]

	if r.Tidy, err = s.tidyOnce(now); err != nil {
		return r, err
	}
	r.AI, err = s.aiHealth()
	return r, err
}

// topFolder is the first part of a page's path, or "" for a page that is in
// no folder.
func topFolder(pagePath string) string {
	top, _, inFolder := strings.Cut(pagePath, "/")
	if !inFolder {
		return ""
	}
	return top
}

// fewestFirst counts the broken links in the pages of each top folder, and
// puts the links of the folder with the fewest first (folders with as many
// as each other go by name), keeping their order within a folder. A link
// someone broke by hand then comes before the many an import can bring in,
// which would otherwise fill the part of the list that is shown.
func fewestFirst(broken []BrokenLink) []BrokenLinkFolder {
	count := map[string]int{}
	for _, b := range broken {
		count[topFolder(b.From.Path)]++
	}
	folders := make([]BrokenLinkFolder, 0, len(count))
	for folder, n := range count {
		folders = append(folders, BrokenLinkFolder{Folder: folder, Count: n})
	}
	order := func(a, b BrokenLinkFolder) int {
		return cmp.Or(cmp.Compare(a.Count, b.Count), strings.Compare(a.Folder, b.Folder))
	}
	slices.SortFunc(folders, order)
	slices.SortStableFunc(broken, func(a, b BrokenLink) int {
		fa, fb := topFolder(a.From.Path), topFolder(b.From.Path)
		return order(BrokenLinkFolder{fa, count[fa]}, BrokenLinkFolder{fb, count[fb]})
	})
	return folders
}
