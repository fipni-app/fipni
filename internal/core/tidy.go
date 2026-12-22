package core

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// The tidy-up check (M12) finds seven kinds of thing worth a look: pages no
// other page links to, pages that are near copies of each other, unfinished
// to-dos nobody has touched for a while, old sources, quotes that are not on the
// page they name (M14), facts written on two to four pages, and lines on five
// or more pages, which are most likely boilerplate. It only reports: nothing
// here changes a page, a to-do or a setting. It runs when asked (the health
// page, "fipni tidy", an agent), never on a schedule.

// NearCopyAt and FactTwiceAt are the word-overlap cut-offs, measured on
// invented and real pages (the invented ones are in tidy_test.go): near copies of a
// page scored 0.69 and 0.91, while the highest pair of real, different pages
// was 0.27; a fact copied or lightly edited scored 0.79 to 1, and every real
// sentence pair at 0.7 or more was the same fact twice. A fact written again
// in other words scores far lower, and is not found.
const (
	NearCopyAt  = 0.5 // pages: the share of 3-word runs they have in common
	FactTwiceAt = 0.7 // sentences: the share of words they have in common
)

// The same cut-offs in thousandths, so the comparisons below are exact
// whole-number sums rather than floating point ones.
const (
	nearCopyAtMilli  = 500
	factTwiceAtMilli = 700
)

// maxTidy is the most of each kind the check lists; it says how many there
// are in all.
const maxTidy = 50

// minFactWords is the fewest words a sentence needs to count as a fact:
// shorter ones ("See the plan.") are alike by chance.
const minFactWords = 8

// maxFactRunes is how much of each sentence is shown.
const maxFactRunes = 300

// BoilerplateAt is the fewest pages a sentence must be on to be listed as
// likely boilerplate (a banner, a footer) rather than as a fact written
// twice: the maintainer's choice, M13.
const BoilerplateAt = 5

// maxWordings is the most different wordings of one fact that are shown.
const maxWordings = 4

// examplesShown is how many of its pages a line of boilerplate, or a folder
// of orphans, names.
const examplesShown = 3

// OrphanFolderAt is the fewest orphan pages a folder needs, its subfolders'
// counted with its own, to be listed as one line rather than one line for
// each page, when they are also at least half its pages: the maintainer's
// choice, M13.
const OrphanFolderAt = 10

// TidyReport is what the tidy-up check found. Each list holds at most maxTidy,
// and its Total says how many there are in all.
type TidyReport struct {
	// No page replaced as a whole is in any of these lists, or in a count.
	//
	// Orphans are pages in use that no other page in use links to, by their
	// path or an old path, and that are in no line of OrphanFolders; the
	// least recently changed first. OrphansAloneTotal is how many there are.
	Orphans           []store.Record
	OrphansAloneTotal int
	// OrphanFolders are folders with OrphanFolderAt orphans or more, at least
	// half their pages, subfolders included: one line each, the highest such
	// folder only, the most orphans first (finding 8). A folder line counts
	// as one line of the 50: they come first, and Orphans fill the rest.
	OrphanFolders      []OrphanFolder
	OrphanFoldersTotal int
	// OrphansTotal is every orphan page, those in folder lines included.
	OrphansTotal int
	// NearCopies are pairs of pages that are near copies: by their words, or
	// (with the AI helper on) by meaning; the closest first.
	NearCopies      []NearCopy
	NearCopiesTotal int
	// StaleTodos are unfinished to-dos (open or taken) not changed for more
	// than TodoStaleDays days; the oldest change first.
	StaleTodos      []StaleTodo
	StaleTodosTotal int
	TodoStaleDays   int
	// OldSources are sources last checked more than SourceMaxAgeDays days
	// ago (M9's rule); the oldest first.
	OldSources       []OldSource
	OldSourcesTotal  int
	SourceMaxAgeDays int
	// MissingQuotes are quotes not on the Fipni page their source names, or
	// whose page is in the trash; by the path of the page that has them.
	MissingQuotes      []MissingQuote
	MissingQuotesTotal int
	// FactsTwice are sentences, alike or nearly, on 2 to BoilerplateAt-1
	// pages: one for each fact, whatever the number of pages; the closest
	// first. A fact whose pages are all near copies of each other by words
	// is left out.
	FactsTwice      []FactTwice
	FactsTwiceTotal int
	// Boilerplate are sentences, alike or nearly, on BoilerplateAt pages or
	// more; the most pages first. Left out as facts are.
	Boilerplate      []Boilerplate
	BoilerplateTotal int
	// Meaning is true when the AI helper's pairs were added to NearCopies;
	// MeaningWaiting is how many pages it has not counted yet.
	Meaning        bool
	MeaningWaiting int
	// Dismissed is how many warnings the person dismissed are hidden: they
	// are in no list and no total.
	Dismissed int
}

// NearCopy is two pages that are near copies of each other.
type NearCopy struct {
	A, B store.Record // A's path comes first
	// Words is the share of 3-word runs they have in common, 0 to 1.
	Words float64
	// ByWords is true when Words is NearCopyAt or more.
	ByWords bool
	// ByMeaning is true when the AI helper found them alike (AlikeAt or
	// more); Meaning is then its similarity.
	ByMeaning bool
	Meaning   float64
}

// FactTwice is one fact written on 2 to BoilerplateAt-1 pages: a group of
// sentences alike at FactTwiceAt or more, each alike to at least one other.
type FactTwice struct {
	Pages []store.Record // every page it is on, by path
	// Wordings are its different wordings (different sets of words), the
	// most pages first, each cut at maxFactRunes characters; at most
	// maxWordings of them, out of WordingsTotal.
	Wordings      []string
	WordingsTotal int
	// LeastAlike is the lowest share of words in common of the pairs of
	// wordings that put it together: 1 when there is one wording.
	LeastAlike float64
	key        string // the words of its most common wording, for its code
	said       string // whoSaysWhat, or "" when every page says the same words
}

// Boilerplate is one line on BoilerplateAt pages or more, such as the banner
// an import puts on every page. It is listed once, not as a fact on each
// pair of pages.
type Boilerplate struct {
	Pages []store.Record // every page it is on, by path
	// Wording is its wording on the most pages (cut at maxFactRunes), and
	// WordingsTotal how many different wordings it has.
	Wording       string
	WordingsTotal int
	key           string
}

// Examples are the first pages a line of boilerplate is on, by path: the
// ones the health page, "fipni tidy" and agents are shown.
func (b Boilerplate) Examples() []store.Record { return b.Pages[:min(len(b.Pages), examplesShown)] }

// OrphanFolder is a folder where most pages are orphans, listed as one line.
type OrphanFolder struct {
	Folder string // its path, without a slash at the end
	// Pages are its orphan pages, its subfolders' included, the least
	// recently changed first; InFolder is how many pages in use it holds.
	Pages    []store.Record
	InFolder int
}

// Examples are the folder's first orphan pages: the ones shown.
func (f OrphanFolder) Examples() []store.Record { return f.Pages[:min(len(f.Pages), examplesShown)] }

// StaleTodo is an unfinished to-do nobody has changed for a while.
type StaleTodo struct {
	store.Todo
	Days int // days since its last change
}

// tidyInput is what the check works on. The caller reads it: the server from
// its store, the person's command from the database and the saved copies.
type tidyInput struct {
	pages []store.Page // in use, with their text and sources
	// texts is the text of every page in use as Fipni last saved it, which is
	// what quotes are looked for in.
	texts []store.PageText
	// movedTo says where the page an old path leads to is now, or "".
	movedTo func(oldPath string) string
	// trashed reports whether the page that was at a path is in the trash.
	trashed func(pagePath string) bool
	todos   []store.Todo // unfinished, changed before the stale moment, oldest first
	// alike are the AI helper's pairs of pages that look alike (readAlike);
	// none when it is off.
	aiOn      bool
	alike     []alikePair
	aiWaiting int
	// dismissed are the person's dismissals: the fingerprints each code was
	// dismissed with.
	dismissed map[string]string
}

// Tidy runs the tidy-up check for an agent, which needs the right to read
// pages. Everything it lists is something that agent may already read.
func (s *Service) Tidy(who string, now time.Time) (TidyReport, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return emptyTidy(s), err
	}
	return s.tidyOnce(now)
}

// PersonTidy is the tidy-up check for the person's health page.
func (s *Service) PersonTidy(now time.Time) (TidyReport, error) { return s.tidyOnce(now) }

func emptyTidy(s *Service) TidyReport {
	settings := s.Settings()
	return TidyReport{Orphans: []store.Record{}, OrphanFolders: []OrphanFolder{}, NearCopies: []NearCopy{}, StaleTodos: []StaleTodo{},
		OldSources: []OldSource{}, MissingQuotes: []MissingQuote{}, FactsTwice: []FactTwice{}, Boilerplate: []Boilerplate{},
		TodoStaleDays: settings.TodoStaleDays, SourceMaxAgeDays: settings.SourceMaxAgeDays}
}

// tidyRun is one check under way, which later askers wait for.
type tidyRun struct {
	done   chan struct{}
	report TidyReport
	err    error
}

// tidyPause, when set by a test, runs inside a check before it reads
// anything, so the test can ask again while it is under way.
var tidyPause func()

// tidyOnce lets one check run at a time: asking while one is under way waits
// for it and gets the same report. Nothing is kept afterwards, so the next
// ask reads everything again. The report is shared: callers only read it.
func (s *Service) tidyOnce(now time.Time) (TidyReport, error) {
	s.tidyMu.Lock()
	if run := s.tidyRunning; run != nil {
		s.tidyMu.Unlock()
		<-run.done
		return run.report, run.err
	}
	run := &tidyRun{done: make(chan struct{})}
	s.tidyRunning = run
	s.tidyMu.Unlock()
	defer func() {
		s.tidyMu.Lock()
		s.tidyRunning = nil
		s.tidyMu.Unlock()
		close(run.done)
	}()
	if tidyPause != nil {
		tidyPause()
	}
	run.report, run.err = s.tidy(now)
	return run.report, run.err
}

// tidy reads what the check needs from the store, then works on it without
// holding the store, so pages can be saved meanwhile.
func (s *Service) tidy(now time.Time) (TidyReport, error) {
	settings := s.Settings()
	in := tidyInput{movedTo: func(p string) string { return livePageFrom(s.store.Access, p) },
		trashed: func(p string) bool { return trashedAt(s.store.Access, p) }}
	texts, err := s.store.Texts()
	if err != nil {
		return emptyTidy(s), err
	}
	in.texts = texts
	if in.pages, err = savedPages(s.store.Dir(), texts); err != nil {
		return emptyTidy(s), err
	}
	if in.todos, _, err = s.store.Todos(staleQuery(now, settings.TodoStaleDays)); err != nil {
		return emptyTidy(s), err
	}
	if in.dismissed, err = s.store.TidyDismissals(); err != nil {
		return emptyTidy(s), err
	}
	if client := s.ai.Load(); client != nil {
		if err := in.readAlike(s.store.Access, client.Model()); err != nil {
			return emptyTidy(s), err
		}
	}
	return tidyOf(in, settings.TodoStaleDays, settings.SourceMaxAgeDays, now), nil
}

// staleQuery asks for the unfinished to-dos not changed for more than days.
// It asks for all of them, not only 50, so that dismissed ones can be taken
// out before the list is cut: they are few, as each agent may have at most
// MaxOpenTodos unfinished.
func staleQuery(now time.Time, days int) store.TodoQuery {
	return store.TodoQuery{State: store.TodoOpen, ChangedBefore: now.Add(-time.Duration(days) * 24 * time.Hour),
		OldestChangeFirst: true, Limit: math.MaxInt32}
}

// savedPages reads each page in use as Fipni last saved it, with its sources,
// from its saved copy and not from the page's file: a change made to the file
// outside Fipni counts once the person has accepted it, not before. A page whose
// saved copy is missing, unreadable or not the version in the database is left
// out: "fipni check" reports it. The server's check, the person's and Dismiss all
// read pages here, so that a warning one of them shows is there for the others.
func savedPages(dir string, texts []store.PageText) ([]store.Page, error) {
	var out []store.Page
	for _, t := range texts {
		saved, err := store.ReadSavedRevision(dir, t.ID, t.Revision)
		if errors.Is(err, store.ErrOutsideChange) || errors.Is(err, store.ErrNotFound) || (err == nil && saved.Hash != t.Hash) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, store.Page{Record: t.Record, Content: saved.Content, Sources: saved.Sources})
	}
	return out, nil
}

// tidyOf works out the report from what was read. It reads nothing itself,
// so it can be tested, and timed, on its own. Warnings the person dismissed
// are taken out, and counted, before each list is cut at maxTidy.
func tidyOf(in tidyInput, staleDays, sourceDays int, now time.Time) TidyReport {
	return tidyUpTo(in, staleDays, sourceDays, now, maxTidy)
}

// tidyUpTo is tidyOf with each list cut at limit lines: "fipni tidy --all"
// asks for every line (M13, finding 9).
func tidyUpTo(in tidyInput, staleDays, sourceDays int, now time.Time, limit int) TidyReport {
	r := TidyReport{TodoStaleDays: staleDays, SourceMaxAgeDays: sourceDays, Meaning: in.aiOn, MeaningWaiting: in.aiWaiting}
	all := tidyAll(in, sourceDays, now)
	shown := func(m tidyMark) bool {
		if isDismissed(in.dismissed, m) {
			r.Dismissed++
			return false
		}
		return true
	}

	// A page dismissed alone is taken out first; then a dismissed folder
	// hides every orphan left in it and in its subfolders, and counts once.
	orphans := keep(all.orphans, orphanMark, shown)
	hiding := map[string]bool{}
	orphans = slices.DeleteFunc(orphans, func(o store.Record) bool {
		for _, f := range foldersOf(o.Path) {
			if isDismissed(in.dismissed, orphanFolderMark(f)) {
				if !hiding[f] {
					hiding[f] = true
					r.Dismissed++
				}
				return true
			}
		}
		return false
	})
	folders, alone := orphanFolders(orphans, all.pages)
	r.OrphansTotal, r.OrphanFoldersTotal, r.OrphansAloneTotal = len(orphans), len(folders), len(alone)
	r.OrphanFolders = folders[:min(len(folders), limit)]
	r.Orphans = alone[:min(len(alone), limit-len(r.OrphanFolders))]

	r.StaleTodos = keep(all.stale, StaleTodo.mark, shown)
	r.StaleTodosTotal, r.StaleTodos = len(r.StaleTodos), r.StaleTodos[:min(len(r.StaleTodos), limit)]

	r.OldSources = keep(all.old, OldSource.mark, shown)
	r.OldSourcesTotal, r.OldSources = len(r.OldSources), r.OldSources[:min(len(r.OldSources), limit)]

	r.MissingQuotes = keep(all.quotes, MissingQuote.mark, shown)
	r.MissingQuotesTotal, r.MissingQuotes = len(r.MissingQuotes), r.MissingQuotes[:min(len(r.MissingQuotes), limit)]

	near := keep(all.near, NearCopy.mark, shown)
	r.NearCopiesTotal, r.NearCopies = len(near), near[:min(len(near), limit)]

	facts := keep(all.facts, FactTwice.mark, shown)
	r.FactsTwiceTotal, r.FactsTwice = len(facts), facts[:min(len(facts), limit)]

	boilerplate := keep(all.boilerplate, Boilerplate.mark, shown)
	r.BoilerplateTotal, r.Boilerplate = len(boilerplate), boilerplate[:min(len(boilerplate), limit)]
	return r
}

// tidyLists are every warning of each kind, in the order they are listed,
// dismissed ones included and no list cut.
type tidyLists struct {
	// pages are those the warnings are about: the ones in use, without those
	// replaced as a whole. What a folder of orphans holds is counted in them.
	pages       []store.Page
	orphans     []store.Record
	stale       []StaleTodo
	old         []OldSource
	quotes      []MissingQuote
	near        []NearCopy
	facts       []FactTwice
	boilerplate []Boilerplate
}

// tidyAll works out every warning from what was read.
func tidyAll(in tidyInput, sourceDays int, now time.Time) tidyLists {
	var all tidyLists
	// A page replaced as a whole is kept to be read, not to be kept up, so it
	// gets no warning of any kind (M14 step 8c). Its links still count: the mark
	// itself leads to the newer page, which is then no orphan.
	everyPage := in.pages
	in.pages = notReplaced(everyPage)
	all.pages = in.pages
	all.orphans = orphans(in.pages, everyPage, in.movedTo)
	slices.SortFunc(all.orphans, func(a, b store.Record) int {
		return cmp.Or(a.Updated.Compare(b.Updated), strings.Compare(a.Path, b.Path))
	})

	all.stale = []StaleTodo{}
	for _, t := range in.todos {
		all.stale = append(all.stale, StaleTodo{t, int(now.Sub(t.Updated).Hours() / 24)})
	}

	all.old = oldSources(in.pages, sourceDays, now)
	all.quotes = missingQuotes(in)

	// Nor is a replaced fact compared: only what still holds can be written
	// twice.
	holds := withoutReplacedFacts(in.pages)
	sw := newSwaps(holds)
	near := nearCopies(holds, in.alike, sw)
	// Only near copies by words are left out of the facts: the helper's
	// pairs are added on top, and must not change what words find. A near
	// copy the person dismissed still is one, so it stays out too.
	isNear := map[[2]string]bool{}
	for _, n := range near {
		if n.ByWords {
			isNear[[2]string{n.A.ID, n.B.ID}] = true
		}
	}
	all.near = near

	all.facts, all.boilerplate = factsTwice(holds, isNear, sw)
	return all
}

// keep returns the items shown says to keep, in order.
func keep[T any](list []T, mark func(T) tidyMark, shown func(tidyMark) bool) []T {
	out := make([]T, 0, len(list))
	for _, x := range list {
		if shown(mark(x)) {
			out = append(out, x)
		}
	}
	return out
}

// orphans are those of these pages that no other page in use links to, by
// their path or an old path that leads to them. A page linking to itself does
// not count. The links are looked for in everyPage in use.
func orphans(pages, everyPage []store.Page, movedTo func(string) string) []store.Record {
	inUse := map[string]bool{}
	for _, p := range everyPage {
		inUse[p.Path] = true
	}
	linked := map[string]bool{}
	for _, p := range everyPage {
		for _, target := range links.Targets(p.Content) {
			if !inUse[target] {
				target = movedTo(target)
			}
			if target != "" && target != p.Path {
				linked[target] = true
			}
		}
	}
	out := []store.Record{}
	for _, p := range pages {
		if !linked[p.Path] {
			out = append(out, p.Record)
		}
	}
	return out
}

// foldersOf are the folders a page path is in, the highest first: "a/b/c"
// is in "a" and "a/b". A page at the top is in none.
func foldersOf(pagePath string) []string {
	var out []string
	for i, c := range pagePath {
		if c == '/' {
			out = append(out, pagePath[:i])
		}
	}
	return out
}

// orphanFolders puts each orphan in the line of the highest folder above it
// that has OrphanFolderAt orphans or more, at least half its pages in use,
// its subfolders' counted with its own (the maintainer's answer). Pages replaced
// as a whole are not among them (the maintainer's answer, M14). The others are
// alone, in the order given. Folder lines come the most orphans first.
func orphanFolders(orphans []store.Record, pages []store.Page) ([]OrphanFolder, []store.Record) {
	inFolder, orphansIn := map[string]int{}, map[string]int{}
	for _, p := range pages {
		for _, f := range foldersOf(p.Path) {
			inFolder[f]++
		}
	}
	for _, o := range orphans {
		for _, f := range foldersOf(o.Path) {
			orphansIn[f]++
		}
	}
	at := map[string]int{}
	lines := []OrphanFolder{}
	alone := []store.Record{}
	for _, o := range orphans {
		line := ""
		for _, f := range foldersOf(o.Path) {
			if n := orphansIn[f]; n >= OrphanFolderAt && 2*n >= inFolder[f] {
				line = f
				break
			}
		}
		if line == "" {
			alone = append(alone, o)
			continue
		}
		i, found := at[line]
		if !found {
			i = len(lines)
			at[line] = i
			lines = append(lines, OrphanFolder{Folder: line, InFolder: inFolder[line]})
		}
		lines[i].Pages = append(lines[i].Pages, o)
	}
	slices.SortStableFunc(lines, func(a, b OrphanFolder) int {
		return cmp.Or(cmp.Compare(len(b.Pages), len(a.Pages)), strings.Compare(a.Folder, b.Folder))
	})
	return lines, alone
}

// oldSources lists the sources last checked more than maxDays days before
// today on this computer's clock, the oldest first. Sources with no date
// have no age, and are not listed.
func oldSources(pages []store.Page, maxDays int, now time.Time) []OldSource {
	out := []OldSource{}
	y, m, d := now.Local().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	for _, page := range pages {
		for _, src := range page.Sources {
			checked, err := time.Parse(sourceDateShape, src.Checked)
			if err != nil {
				continue // no date, so no age
			}
			if days := int(today.Sub(checked).Hours() / 24); days > maxDays {
				out = append(out, OldSource{Page: page.Record, Source: src, Days: days})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b OldSource) int { return b.Days - a.Days })
	return out
}

// nearCopies finds pairs of pages that share most of their 3-word runs, and
// adds the AI helper's pairs of pages that look alike. Two pages that are the
// same outline with only a few topic words swapped (sibling start-here pages)
// are neither: they are alike on purpose.
func nearCopies(pages []store.Page, alike []alikePair, sw *swaps) []NearCopy {
	sets := make([][]uint64, len(pages))
	for i, p := range pages {
		sets[i] = shingles(pageWords(p))
	}
	found := map[[2]int]*NearCopy{}
	pair := func(i, j int) *NearCopy {
		if pages[j].Path < pages[i].Path {
			i, j = j, i
		}
		key := [2]int{i, j}
		if found[key] == nil {
			inter, union := overlap(sets[i], sets[j])
			found[key] = &NearCopy{A: pages[i].Record, B: pages[j].Record, Words: share(inter, union)}
		}
		return found[key]
	}
	similarPairs(sets, nearCopyAtMilli, func(i, j, _, _ int) {
		n := pair(i, j)
		if !sw.swapped(pages[i], pages[j]) {
			n.ByWords = true
		}
	})
	at := map[string]int{}
	for i, p := range pages {
		at[p.ID] = i
	}
	for _, two := range alike {
		i, foundA := at[two.a]
		j, foundB := at[two.b]
		if !foundA || !foundB { // a page Fipni cannot read now
			continue
		}
		if sw.swapped(pages[i], pages[j]) {
			continue
		}
		n := pair(i, j)
		n.ByMeaning, n.Meaning = true, two.similarity
	}
	out := []NearCopy{}
	for _, n := range found {
		if n.ByWords || n.ByMeaning {
			out = append(out, *n)
		}
	}
	slices.SortFunc(out, func(x, y NearCopy) int {
		return cmp.Or(cmp.Compare(max(y.Words, y.Meaning), max(x.Words, x.Meaning)),
			strings.Compare(x.A.Path, y.A.Path), strings.Compare(x.B.Path, y.B.Path))
	})
	return out
}

// wording is one set of words that sentences hold, with the pages they are
// on.
type wording struct {
	words []uint64
	text  string // the first such sentence found, cut at maxFactRunes
	pages []int  // where they are, each page once
}

// factsTwice finds sentences that are alike, or nearly, on two pages or more,
// and gives one warning for each: a fact written twice on 2 to
// BoilerplateAt-1 pages, likely boilerplate on more (finding 7). Sentences
// with the same words are counted once, and each alike pair of wordings is
// merged into its group as it is found (union-find), never kept: memory grows
// with the sentences, not with the pairs of pages, so a line on 1,500 pages
// is one group, not a million pairs. A group whose pages are all near copies
// of each other by words is left out: they share most sentences anyway.
func factsTwice(pages []store.Page, isNear map[[2]string]bool, sw *swaps) ([]FactTwice, []Boilerplate) {
	var ws []wording
	at := map[string]int{}
	for i, p := range pages {
		for _, s := range sentences(p.Content) {
			key := wordsKey(s.words)
			k, found := at[key]
			if !found {
				k = len(ws)
				at[key] = k
				ws = append(ws, wording{words: s.words, text: s.text})
			}
			if n := len(ws[k].pages); n == 0 || ws[k].pages[n-1] != i {
				ws[k].pages = append(ws[k].pages, i)
			}
		}
	}

	// parent links each wording towards its group's first. least is, for
	// each wording, the lowest share of words of the alike pairs found with
	// it: a group's lowest is the lowest of its wordings'.
	parent := make([]int, len(ws))
	least := make([]float64, len(ws))
	sets := make([][]uint64, len(ws))
	for k := range ws {
		parent[k], least[k], sets[k] = k, 1, ws[k].words
	}
	find := func(k int) int {
		for parent[k] != k {
			parent[k] = parent[parent[k]]
			k = parent[k]
		}
		return k
	}
	similarPairs(sets, factTwiceAtMilli, func(a, b, inter, union int) {
		least[a] = min(least[a], share(inter, union))
		if ra, rb := find(a), find(b); ra != rb {
			parent[rb] = ra
		}
	})

	groups := map[int][]int{}
	for k := range ws {
		root := find(k)
		groups[root] = append(groups[root], k)
	}
	facts, boilerplate := []FactTwice{}, []Boilerplate{}
	stamp := make([]int, len(pages)) // stamp[i] == n: page i is in group n already
	n := 0
	for _, members := range groups {
		n++
		var on []store.Record
		lowest := 1.0
		for _, k := range members {
			lowest = min(lowest, least[k])
			for _, i := range ws[k].pages {
				if stamp[i] != n {
					stamp[i] = n
					on = append(on, pages[i].Record)
				}
			}
		}
		if len(on) < 2 {
			continue
		}
		slices.SortFunc(on, func(a, b store.Record) int { return strings.Compare(a.Path, b.Path) })
		if allNear(on, isNear) || sw.all(on) {
			continue
		}
		slices.SortFunc(members, func(a, b int) int {
			return cmp.Or(cmp.Compare(len(ws[b].pages), len(ws[a].pages)), strings.Compare(ws[a].text, ws[b].text),
				strings.Compare(wordsKey(ws[a].words), wordsKey(ws[b].words)))
		})
		key := wordsKey(ws[members[0]].words)
		if len(on) >= BoilerplateAt {
			boilerplate = append(boilerplate, Boilerplate{Pages: on, Wording: ws[members[0]].text,
				WordingsTotal: len(members), key: key})
			continue
		}
		f := FactTwice{Pages: on, WordingsTotal: len(members), LeastAlike: lowest, key: key}
		for _, k := range members[:min(len(members), maxWordings)] {
			f.Wordings = append(f.Wordings, ws[k].text)
		}
		if len(members) > 1 {
			f.said = whoSaysWhat(members, ws, pages)
		}
		facts = append(facts, f)
	}
	slices.SortFunc(facts, func(x, y FactTwice) int {
		return cmp.Or(cmp.Compare(y.LeastAlike, x.LeastAlike), cmp.Compare(len(y.Pages), len(x.Pages)),
			strings.Compare(x.Pages[0].Path, y.Pages[0].Path), strings.Compare(x.key, y.key))
	})
	slices.SortFunc(boilerplate, func(x, y Boilerplate) int {
		return cmp.Or(cmp.Compare(len(y.Pages), len(x.Pages)), strings.Compare(x.Wording, y.Wording),
			strings.Compare(x.key, y.key))
	})
	return facts, boilerplate
}

// whoSaysWhat is a fingerprint of which page says which wordings of a fact. It
// changes when the words of one of them do, and with nothing else on the pages.
func whoSaysWhat(members []int, ws []wording, pages []store.Page) string {
	var lines []string
	for _, k := range members {
		words := hex.EncodeToString([]byte(wordsKey(ws[k].words)))
		for _, i := range ws[k].pages {
			lines = append(lines, pages[i].ID+" "+words)
		}
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return "said " + hex.EncodeToString(sum[:])
}

// topicSwapWords is the most words that may differ on each side for two
// pages to count as the same outline with only the topic swapped.
const topicSwapWords = 4

// topicSwapSame is how alike two pages must be, after those topic words are
// set aside, to count as that swap rather than as two different pages.
const topicSwapSame = 0.95

// swaps tells, during one check, which pages are topic-swapped siblings. The
// near copies and the facts written twice both ask, so each pair is worked
// out once, and so is each page's topic: finding a page's first heading reads
// the whole page.
type swaps struct {
	byID   map[string]store.Page
	pairs  map[[2]string]bool
	topics map[string]map[string]bool
}

func newSwaps(pages []store.Page) *swaps {
	sw := &swaps{byID: make(map[string]store.Page, len(pages)), pairs: map[[2]string]bool{}, topics: map[string]map[string]bool{}}
	for _, p := range pages {
		sw.byID[p.ID] = p
	}
	return sw
}

// swapped is true when two pages share an outline and differ in at most
// topicSwapWords words on each side, and each of those words is the page's
// topic: it is in that page's title, first heading or last path part. That is
// sibling starter pages such as backups/start-here and network/start-here.
// A copy in which a fact was edited (02:00 to 03:00, Alice to Bob) differs in
// as few words, but they are not its topic, so it is still a near copy. Real
// near copies either share almost every word already or differ in more words.
func (sw *swaps) swapped(pa, pb store.Page) bool {
	key := [2]string{pa.ID, pb.ID}
	if pb.ID < pa.ID {
		key = [2]string{pb.ID, pa.ID}
	}
	got, found := sw.pairs[key]
	if !found {
		got = sw.check(pa, pb)
		sw.pairs[key] = got
	}
	return got
}

func (sw *swaps) check(pa, pb store.Page) bool {
	a, b := pageWords(pa), pageWords(pb)
	onlyA, onlyB := uniqueWords(a, b)
	if len(onlyA) < 1 || len(onlyB) < 1 || len(onlyA) > topicSwapWords || len(onlyB) > topicSwapWords {
		return false
	}
	// The outline is the words both have. Pages that share none, such as two
	// empty pages with other titles, have no outline in common.
	if !sharesAWord(a, b) {
		return false
	}
	if !allIn(onlyA, sw.topic(pa)) || !allIn(onlyB, sw.topic(pb)) {
		return false
	}
	swapped := map[string]bool{}
	for _, w := range onlyA {
		swapped[w] = true
	}
	for _, w := range onlyB {
		swapped[w] = true
	}
	inter, union := overlap(shingles(replaceWords(a, swapped)), shingles(replaceWords(b, swapped)))
	return union > 0 && float64(inter)/float64(union) >= topicSwapSame
}

func uniqueWords(a, b []string) (onlyA, onlyB []string) {
	inA, inB := map[string]bool{}, map[string]bool{}
	for _, w := range a {
		inA[w] = true
	}
	for _, w := range b {
		inB[w] = true
	}
	for w := range inA {
		if !inB[w] {
			onlyA = append(onlyA, w)
		}
	}
	for w := range inB {
		if !inA[w] {
			onlyB = append(onlyB, w)
		}
	}
	return onlyA, onlyB
}

func sharesAWord(a, b []string) bool {
	inA := make(map[string]bool, len(a))
	for _, w := range a {
		inA[w] = true
	}
	return slices.ContainsFunc(b, func(w string) bool { return inA[w] })
}

func replaceWords(words []string, swap map[string]bool) []string {
	out := make([]string, len(words))
	for i, w := range words {
		if swap[w] {
			out[i] = "\x00"
			continue
		}
		out[i] = w
	}
	return out
}

// topic is the words that name the page's topic: those in its title, its
// first heading, and the last part of its path.
func (sw *swaps) topic(p store.Page) map[string]bool {
	if topic, found := sw.topics[p.ID]; found {
		return topic
	}
	text := p.Title + "\n" + path.Base(p.Path)
	if at := links.Headings(p.Content); len(at) > 0 {
		text += "\n" + ai.HeadingText(p.Content, at[0])
	}
	topic := map[string]bool{}
	for _, w := range wordsOf(text) {
		topic[w] = true
	}
	sw.topics[p.ID] = topic
	return topic
}

func allIn(words []string, set map[string]bool) bool {
	for _, w := range words {
		if !set[w] {
			return false
		}
	}
	return true
}

// all is true when every two of these pages are topic-swapped siblings, so a
// sentence they share is their outline, not a fact written twice.
func (sw *swaps) all(on []store.Record) bool {
	if len(on) < 2 {
		return false
	}
	for i := range on {
		for j := i + 1; j < len(on); j++ {
			a, aOK := sw.byID[on[i].ID]
			b, bOK := sw.byID[on[j].ID]
			if !aOK || !bOK || !sw.swapped(a, b) {
				return false
			}
		}
	}
	return true
}

// allNear is true when every two of these pages, sorted by path, are near
// copies by words.
func allNear(on []store.Record, isNear map[[2]string]bool) bool {
	for i := range on {
		for j := i + 1; j < len(on); j++ {
			if !isNear[[2]string{on[i].ID, on[j].ID}] {
				return false
			}
		}
	}
	return true
}

// wordsKey is a set of words as a string, to look it up or compare it.
func wordsKey(words []uint64) string {
	b := make([]byte, 0, 8*len(words))
	for _, w := range words {
		b = binary.LittleEndian.AppendUint64(b, w)
	}
	return string(b)
}

// share is inter/union rounded to 3 places, for showing.
func share(inter, union int) float64 {
	if union == 0 {
		return 0
	}
	return math.Round(float64(inter)/float64(union)*1000) / 1000
}

// similarPairs finds every pair of sets whose share of elements in common
// (in common, out of all in either) is at least atMilli thousandths, and
// hands each to found, the earlier set first, with the elements in common and
// in all. It keeps no list of them: a caller that needs one makes it. Each
// set must be sorted, without repeats.
//
// Comparing every pair would grow with the square of the sets. Instead each
// set is indexed by its rarest few elements (its "prefix"), and only sets
// that share one are compared. This misses nothing: two sets with that much
// in common always share an element of their prefixes, so the result is
// exactly what comparing every pair would give (a test checks this).
func similarPairs(sets [][]uint64, atMilli int, found func(i, j, inter, union int)) {
	count := map[uint64]int{}
	for _, s := range sets {
		for _, e := range s {
			count[e]++
		}
	}
	index := map[uint64][]int{}
	seen := make([]int, len(sets)) // seen[j] == i+1: set j was compared with set i
	for i, s := range sets {
		if len(s) == 0 {
			continue
		}
		rarest := slices.Clone(s)
		slices.SortFunc(rarest, func(a, b uint64) int { return cmp.Or(cmp.Compare(count[a], count[b]), cmp.Compare(a, b)) })
		// Two sets at the cut-off share at least ceil(at × size) elements of
		// each, so any size - that + 1 of them include a shared one.
		need := (atMilli*len(s) + 999) / 1000
		prefix := rarest[:len(s)-need+1]
		for _, e := range prefix {
			for _, j := range index[e] {
				if seen[j] == i+1 {
					continue
				}
				seen[j] = i + 1
				// A set much smaller than the other cannot share enough.
				small, large := min(len(s), len(sets[j])), max(len(s), len(sets[j]))
				if small*1000 < atMilli*large {
					continue
				}
				if inter, union := overlap(sets[j], s); inter*1000 >= atMilli*union {
					found(j, i, inter, union)
				}
			}
		}
		for _, e := range prefix {
			index[e] = append(index[e], i)
		}
	}
}

// overlap counts the elements two sorted sets have in common, and in all.
func overlap(a, b []uint64) (inter, union int) {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			inter++
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return inter, len(a) + len(b) - inter
}

// wordsOf splits text into lower-case words: runs of letters, digits and
// underscores; everything else separates them.
func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != '_'
	})
}

// htmlComment matches a comment such as the templates' closing advice, which
// is not part of what a page says.
var htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)

// pageWords are a page's title and text as words, comments left out.
func pageWords(p store.Page) []string {
	return wordsOf(p.Title + "\n\n" + htmlComment.ReplaceAllString(p.Content, " "))
}

// shingles are the hashes of every run of 3 words, sorted, without repeats.
// A text of fewer than 3 words is one run of what it has.
func shingles(words []string) []uint64 {
	if len(words) == 0 {
		return nil
	}
	var out []uint64
	for i := 0; i+3 <= len(words) || i == 0; i++ {
		out = append(out, hashWords(words[i:min(i+3, len(words))]))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func hashWords(words []string) uint64 {
	h := fnv.New64a()
	for _, w := range words {
		h.Write([]byte(w))
		h.Write([]byte{0})
	}
	return h.Sum64()
}

// sentence is one sentence of a page, as text and as its set of words.
type sentence struct {
	text  string
	words []uint64
}

var (
	// blank matches a template's "<fill this in>", and HTML tags.
	blank = regexp.MustCompile(`<[^<>\n]*>`)
	// blockStart matches a line that starts its own block: a list item, a
	// table row or a quote.
	blockStart = regexp.MustCompile(`^\s*([-*+]\s|\d+[.)]\s|\||>)`)
	// blockMarks are the marks at the start of such a line.
	blockMarks = regexp.MustCompile(`^\s*([-*+]\s+|\d+[.)]\s+|\|\s*|>\s*)+`)
	// sentenceEnd is where one sentence ends and the next begins.
	sentenceEnd = regexp.MustCompile(`[.!?]\s+`)
)

// sentences splits a page's text into the sentences that can count as facts:
// of minFactWords words or more, outside code blocks, headings, comments and
// placeholders. Lines wrapped inside a paragraph are joined first, so a
// sentence over two lines stays whole.
func sentences(content string) []sentence {
	content = htmlComment.ReplaceAllString(content, " ")
	var blocks []string
	var current []string
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, strings.Join(current, " "))
			current = nil
		}
	}
	fence := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "```"), strings.HasPrefix(trimmed, "~~~"):
			flush()
			fence = trimmed[:3]
		case trimmed == "", strings.HasPrefix(trimmed, "#"):
			flush() // a heading is a title, not a fact
		case blockStart.MatchString(line):
			flush()
			current = []string{blockMarks.ReplaceAllString(line, "")}
		default:
			current = append(current, trimmed)
		}
	}
	flush()
	var out []sentence
	for _, block := range blocks {
		block = blank.ReplaceAllString(block, " ")
		rest := block
		for rest != "" {
			text := rest
			if end := sentenceEnd.FindStringIndex(rest); end != nil {
				text, rest = rest[:end[0]+1], rest[end[1]:]
			} else {
				rest = ""
			}
			words := wordsOf(text)
			if len(words) < minFactWords {
				continue
			}
			set := make([]uint64, 0, len(words))
			for _, w := range words {
				set = append(set, hashWords([]string{w}))
			}
			slices.Sort(set)
			out = append(out, sentence{cut(strings.Join(strings.Fields(text), " "), maxFactRunes), slices.Compact(set)})
		}
	}
	return out
}

// cut shortens text to at most n characters, marking the cut with "…".
func cut(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n-1]) + "…"
}
