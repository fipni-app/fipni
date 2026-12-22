package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// The person's side of the tidy-up check (M12): "fipni tidy" shows every
// warning with a short code, and "fipni tidy dismiss CODE ..." hides those the
// person says are fine (the maintainer's decision). A dismissal keeps the
// fingerprints of what the warning is about, and the warning shows again as
// soon as one changes; a few kinds keep none, and say why at their mark. No
// agent door leads here: agents only see how many warnings are dismissed.
// These open only the database and Fipni's saved copies of pages, so they work
// while the server runs.

// The kinds of warning.
const (
	TidyOrphan    = "orphan"
	TidyNearCopy  = "near_copy"
	TidyStaleTodo = "stale_todo"
	TidyOldSource = "old_source"
	TidyFactTwice = "fact_twice"
	// TidyMissingQuote is a quote that is not on the page its source names (M14).
	TidyMissingQuote = "missing_quote"
	// TidyBoilerplate is a line on BoilerplateAt pages or more (M13).
	TidyBoilerplate = "boilerplate"
	// TidyOrphanFolder is a folder of orphans, listed as one line (M13).
	TidyOrphanFolder = "orphan_folder"
)

// tidyLetters start each kind's codes.
var tidyLetters = map[string]string{TidyOrphan: "o", TidyNearCopy: "n", TidyStaleTodo: "t",
	TidyOldSource: "s", TidyMissingQuote: "q", TidyFactTwice: "f", TidyBoilerplate: "b", TidyOrphanFolder: "o"}

// ErrNoTidyCode is dismissing a code that no warning has now.
var ErrNoTidyCode = i18n.Err("err_tidy_no_code")

// ErrTidyMismatch is dismissing a warning whose kind or target does not match
// the warning that has that code now.
var ErrTidyMismatch = i18n.Err("err_tidy_mismatch")

// tidyMark identifies one warning. Its code stays the same from one check to
// the next, because it is made from what the warning is about (permanent page
// IDs, a to-do's number), never from paths or text. Its fingerprints change
// when what it is about changes.
type tidyMark struct {
	Code         string
	Kind         string
	About        string // for people and the log: paths, or a to-do's number
	Fingerprints string
	// Older is what an earlier Fipni would have saved as its fingerprints, when
	// that was something else: a dismissal made then holds while it matches.
	Older string
}

// newMark makes a mark. The code is a letter for the kind and the first 8
// hex digits of a SHA-256 of the kind and the IDs: short enough to type, and
// two warnings among thousands are very unlikely to share one. If two ever
// did, a dismissal still hides only the one whose fingerprints it holds.
func newMark(kind string, ids []string, fingerprints, about string) tidyMark {
	sum := sha256.Sum256([]byte(kind + "\x00" + strings.Join(ids, "\x00")))
	return tidyMark{Code: tidyLetters[kind] + "-" + hex.EncodeToString(sum[:4]), Kind: kind, About: about, Fingerprints: fingerprints}
}

// An orphan page's mark has no fingerprints (M13, finding 9): editing the
// page does not make it less of an orphan, so a dismissal holds until it is
// undismissed, or until the page is linked to and is no orphan.
func orphanMark(r store.Record) tidyMark {
	return newMark(TidyOrphan, []string{r.ID}, "", r.Path)
}

// isDismissed is true when the person dismissed this warning and it still
// holds: its fingerprints are the ones it was dismissed with, or it keeps
// none (an orphan page, a folder of orphans, a line of boilerplate, a missing
// quote, a fact in the same words on every page), and then its code alone decides, whatever an
// earlier Fipni saved with it. Old sources of one page can share a code: each is
// hidden while its own fingerprint is among those saved.
func isDismissed(dismissed map[string]string, m tidyMark) bool {
	fingerprints, found := dismissed[m.Code]
	if !found {
		return false
	}
	if m.Kind == TidyOldSource && hasEach(strings.Fields(fingerprints), strings.Fields(m.Fingerprints)) {
		return true
	}
	return m.Fingerprints == "" || fingerprints == m.Fingerprints || (m.Older != "" && fingerprints == m.Older)
}

// hasEach is true when every one of these is among the saved ones.
func hasEach(saved, these []string) bool {
	return !slices.ContainsFunc(these, func(f string) bool { return !slices.Contains(saved, f) })
}

// The mark of a folder of orphans is made from its path: a folder has no ID.
// It has no fingerprints: once dismissed it hides the folder's orphans,
// later ones too, until it is undismissed.
func orphanFolderMark(folder string) tidyMark {
	return newMark(TidyOrphanFolder, []string{folder}, "", folder+"/")
}

func (f OrphanFolder) mark() tidyMark { return orphanFolderMark(f.Folder) }

func (n NearCopy) mark() tidyMark { return pairMark(TidyNearCopy, n.A, n.B) }

// The mark of a fact written twice is made from the IDs of its pages and the
// words of its most common wording, so two facts on the same pages have
// codes of their own. An edit that leaves the fact alone does not bring it
// back. In the same words on every page, it has no fingerprints: the code holds
// the pages and the words, so other words, or a page more or less, is another
// code or another wording. In several wordings, the code holds only the most
// common one, so the fingerprint is which page says which: pages that stop
// agreeing, "at 02:00" and "at 05:00", often keep their code.
//
// Until 2026-12-19 the fingerprints were those of the whole pages (Older), so
// any edit brought it back. A dismissal made before M13 was for a pair of
// pages, with the pair's code, and matches no fact now (the maintainer's answer).
func (f FactTwice) mark() tidyMark {
	byID := slices.Clone(f.Pages)
	slices.SortFunc(byID, func(a, b store.Record) int { return strings.Compare(a.ID, b.ID) })
	var ids, hashes, paths []string
	for _, p := range byID {
		ids, hashes = append(ids, p.ID), append(hashes, p.Hash)
	}
	for _, p := range f.Pages {
		paths = append(paths, p.Path)
	}
	m := newMark(TidyFactTwice, append(ids, f.key), f.said, strings.Join(paths, " "))
	m.Older = strings.Join(hashes, " ")
	return m
}

// The mark of a line of boilerplate is made from its words alone, and has no
// fingerprints: once dismissed, it stays hidden whatever pages gain or lose
// the line (the maintainer's answer). Its about names the first pages.
func (b Boilerplate) mark() tidyMark {
	var paths []string
	for _, p := range b.Examples() {
		paths = append(paths, p.Path)
	}
	about := strings.Join(paths, " ")
	if more := len(b.Pages) - len(paths); more > 0 {
		about += " +" + strconv.Itoa(more)
	}
	return newMark(TidyBoilerplate, []string{b.key}, "", about)
}

func (t StaleTodo) mark() tidyMark {
	number := strconv.FormatInt(t.ID, 10)
	return newMark(TidyStaleTodo, []string{number}, "version "+strconv.Itoa(t.Version), "#"+number)
}

// The mark of an old source is made from its page's ID and where it is from;
// its fingerprint is the rest of the source, the day it was checked and its
// quote. So a change to the source brings it back, and no other edit of the
// page does (the maintainer's answers, M14). A page may name one place twice,
// with two quotes: both have one code, and marksByCode puts their fingerprints
// together, so one dismissal hides both and each comes back by itself.
//
// Until M14 the fingerprint was that of the whole page (Older), so any edit
// brought it back. A dismissal made then does not say which day it was for: it
// holds until the next edit of its page, and the warning shows once more.
func (o OldSource) mark() tidyMark {
	fingerprint := o.Source.Checked
	if o.Source.Quote != "" {
		sum := sha256.Sum256([]byte(o.Source.Quote))
		fingerprint += ":" + hex.EncodeToString(sum[:8])
	}
	m := newMark(TidyOldSource, []string{o.Page.ID, o.Source.From}, fingerprint, o.Page.Path)
	m.Older = o.Page.Hash
	return m
}

// The mark of a missing quote is made from its words and where it says they are
// from, so another quote, or another place, is another warning. It has no
// fingerprints: no other edit, of either page, brings it back (the maintainer's
// answer, M14).
func (q MissingQuote) mark() tidyMark {
	return newMark(TidyMissingQuote, []string{q.Page.ID, q.Source.From, q.Source.Quote}, "", q.Page.Path)
}

// pairMark is the mark of a pair of pages. Which page's path comes first can
// change with a move, so the code and fingerprints go by ID; both pages'
// fingerprints are kept, so a change to either shows the warning again.
func pairMark(kind string, a, b store.Record) tidyMark {
	about := a.Path + " " + b.Path
	if b.ID < a.ID {
		a, b = b, a
	}
	return newMark(kind, []string{a.ID, b.ID}, a.Hash+" "+b.Hash, about)
}

// The codes, for "fipni tidy" to show.
func OrphanCode(r store.Record) string { return orphanMark(r).Code }
func (n NearCopy) Code() string        { return n.mark().Code }
func (f FactTwice) Code() string       { return f.mark().Code }
func (b Boilerplate) Code() string     { return b.mark().Code }
func (f OrphanFolder) Code() string    { return f.mark().Code }
func (t StaleTodo) Code() string       { return t.mark().Code }
func (o OldSource) Code() string       { return o.mark().Code }
func (q MissingQuote) Code() string    { return q.mark().Code }

// About is what a warning is about, for the health page's dismiss form: paths,
// a folder, or a to-do's number. It must match the mark DismissTidy looks up.
func OrphanAbout(r store.Record) string { return orphanMark(r).About }
func (n NearCopy) About() string        { return n.mark().About }
func (f FactTwice) About() string       { return f.mark().About }
func (b Boilerplate) About() string     { return b.mark().About }
func (f OrphanFolder) About() string    { return f.mark().About }
func (t StaleTodo) About() string       { return t.mark().About }
func (o OldSource) About() string       { return o.mark().About }
func (q MissingQuote) About() string    { return q.mark().About }
func (n NearCopy) Kind() string         { return TidyNearCopy }
func (f FactTwice) Kind() string        { return TidyFactTwice }
func (b Boilerplate) Kind() string      { return TidyBoilerplate }
func (f OrphanFolder) Kind() string     { return TidyOrphanFolder }
func (t StaleTodo) Kind() string        { return TidyStaleTodo }
func (o OldSource) Kind() string        { return TidyOldSource }
func (q MissingQuote) Kind() string     { return TidyMissingQuote }

// PersonTidyOf is the tidy-up check for "fipni tidy". It reads the same
// things as the server's check, from the database and from Fipni's saved
// copy of each page's current version, so it works while the server runs.
// Like the server's, it never calls the AI helper's model.
func PersonTidyOf(a *store.Access, dir string, settings config.Config, now time.Time) (TidyReport, error) {
	return personTidy(a, dir, settings, now, maxTidy)
}

// PersonTidyAll is PersonTidyOf with no list cut, for "fipni tidy --all"
// (M13, finding 9). Only the person's command has it: agents and the health
// page get at most 50 of each.
func PersonTidyAll(a *store.Access, dir string, settings config.Config, now time.Time) (TidyReport, error) {
	return personTidy(a, dir, settings, now, math.MaxInt)
}

func personTidy(a *store.Access, dir string, settings config.Config, now time.Time, limit int) (TidyReport, error) {
	in, err := readTidyInput(a, dir, settings, now)
	if err != nil {
		return TidyReport{}, err
	}
	return tidyUpTo(in, settings.TodoStaleDays, settings.SourceMaxAgeDays, now, limit), nil
}

// readTidyInput is personTidyInput; a test may put something else in its
// place, to see what a dismissal reads and when.
var readTidyInput = personTidyInput

// personTidyInput reads what the check works on without the store. A page
// whose saved copy is missing, unreadable or not the version in the database
// is left out, as the server leaves out a page it cannot read: "fipni check"
// reports it.
func personTidyInput(a *store.Access, dir string, settings config.Config, now time.Time) (tidyInput, error) {
	in := tidyInput{movedTo: func(p string) string { return livePageFrom(a, p) },
		trashed: func(p string) bool { return trashedAt(a, p) }}
	texts, err := a.Texts()
	if err != nil {
		return in, err
	}
	in.texts = texts
	for _, t := range texts {
		saved, err := store.ReadSavedRevision(dir, t.ID, t.Revision)
		if errors.Is(err, store.ErrOutsideChange) || errors.Is(err, store.ErrNotFound) || (err == nil && saved.Hash != t.Hash) {
			continue
		}
		if err != nil {
			return in, err
		}
		in.pages = append(in.pages, store.Page{Record: t.Record, Content: saved.Content, Sources: saved.Sources})
	}
	if in.todos, _, err = a.Todos(staleQuery(now, settings.TodoStaleDays)); err != nil {
		return in, err
	}
	if in.dismissed, err = a.TidyDismissals(); err != nil {
		return in, err
	}
	if client := ai.New(settings); client != nil {
		if err := in.readAlike(a, client.Model()); err != nil {
			return in, err
		}
	}
	return in, nil
}

// TidyDismissed is what DismissTidy did with one code.
type TidyDismissed struct {
	Code, Kind, About string
	// Already is true when it was dismissed already and nothing it is about
	// has changed since, so nothing was saved.
	Already bool
	// Lasting is true for a warning that stays hidden until it is undismissed,
	// such as a line of boilerplate. A fact written twice never is: it shows
	// again when its words change. Nor is a missing quote, for the same reason.
	Lasting bool
}

// DismissTidy hides the warnings with these codes, for "fipni tidy dismiss
// CODE ...": only the person dismisses. It runs the check again, once, and
// looks for each code among every warning there is now, dismissed ones
// included, so a code from an older "fipni tidy" works only while its warning is
// still there. When any code is wrong, nothing is saved, and the refusal names
// every wrong one (the maintainer's decision, M14). The fingerprints saved are
// the ones each has now. Logged as "person", a line for each.
func DismissTidy(a *store.Access, dir string, settings config.Config, codes []string, now time.Time) ([]TidyDismissed, error) {
	in, err := readTidyInput(a, dir, settings, now)
	if err != nil {
		return nil, err
	}
	marks := marksByCode(tidyAll(in, settings.SourceMaxAgeDays, now))
	var found []tidyMark
	var bad []string
	for _, code := range typedCodes(codes) {
		m, ok := marks[code]
		if !ok {
			bad = append(bad, code)
			continue
		}
		found = append(found, m)
	}
	if len(bad) > 0 {
		return nil, store.BadTidyCodes(ErrNoTidyCode, bad)
	}
	return dismissMarks(a, in.dismissed, found)
}

// dismissMarks saves these marks as they are: the fingerprints saved are
// the ones the caller found and checked, never those of a later look.
func dismissMarks(a *store.Access, dismissed map[string]string, marks []tidyMark) ([]TidyDismissed, error) {
	var done []TidyDismissed
	var save []store.TidyDismissal
	for _, m := range marks {
		got := TidyDismissed{Code: m.Code, Kind: m.Kind, About: m.About, Lasting: m.Fingerprints == "" && m.Kind != TidyFactTwice && m.Kind != TidyMissingQuote}
		if isDismissed(dismissed, m) {
			got.Already = true
		} else {
			save = append(save, store.TidyDismissal{Code: m.Code, Kind: m.Kind, About: m.About, Fingerprints: m.Fingerprints})
		}
		done = append(done, got)
	}
	if err := a.DismissTidy(save...); err != nil {
		return nil, err
	}
	return done, nil
}

// PersonDismissTidy hides one warning from the health page, as "fipni tidy
// dismiss" does, after checking that the code still names a warning of this
// kind and about this target. It reads the check once: what it saves is the
// warning it checked, not one looked up again by its code, which might have
// changed in between. A wrong code, kind or target changes nothing.
func (s *Service) PersonDismissTidy(code, kind, about string, now time.Time) error {
	settings := s.Settings()
	in, err := readTidyInput(s.store.Access, s.store.Dir(), settings, now)
	if err != nil {
		return err
	}
	codes := typedCodes([]string{code})
	if len(codes) != 1 || codes[0] == "" {
		return store.BadTidyCodes(ErrNoTidyCode, []string{strings.TrimSpace(code)})
	}
	m, found := marksByCode(tidyAll(in, settings.SourceMaxAgeDays, now))[codes[0]]
	if !found {
		return store.BadTidyCodes(ErrNoTidyCode, codes)
	}
	if m.Kind != kind || m.About != about {
		return ErrTidyMismatch
	}
	_, err = dismissMarks(s.store.Access, in.dismissed, []tidyMark{m})
	return err
}

// UndismissTidy shows dismissed warnings again, for "fipni tidy undismiss
// CODE ...". It works whether or not a warning is still there. When any code is
// not dismissed, none is shown again, and the refusal names every such one.
// Logged as "person", a line for each.
func UndismissTidy(a *store.Access, codes []string) ([]store.TidyDismissal, error) {
	return a.UndismissTidy(typedCodes(codes)...)
}

// typedCodes are codes as the person typed them, made ready to look up:
// capitals and spaces do not matter, and one given twice counts once.
func typedCodes(codes []string) []string {
	var out []string
	for _, code := range codes {
		code = strings.ToLower(strings.TrimSpace(code))
		if !slices.Contains(out, code) {
			out = append(out, code)
		}
	}
	return out
}

// marksByCode are the marks of every warning, by code. Old sources that share a
// code are one mark, with the fingerprint of each.
func marksByCode(all tidyLists) map[string]tidyMark {
	var marks []tidyMark
	folders := map[string]bool{}
	for _, r := range all.orphans {
		marks = append(marks, orphanMark(r))
		// Every folder an orphan is in: which of them has a line depends on
		// what is dismissed, and the person may dismiss any line shown.
		for _, f := range foldersOf(r.Path) {
			if !folders[f] {
				folders[f] = true
				marks = append(marks, orphanFolderMark(f))
			}
		}
	}
	for _, n := range all.near {
		marks = append(marks, n.mark())
	}
	for _, t := range all.stale {
		marks = append(marks, t.mark())
	}
	for _, o := range all.old {
		marks = append(marks, o.mark())
	}
	for _, q := range all.quotes {
		marks = append(marks, q.mark())
	}
	for _, f := range all.facts {
		marks = append(marks, f.mark())
	}
	for _, b := range all.boilerplate {
		marks = append(marks, b.mark())
	}
	byCode := map[string]tidyMark{}
	for _, m := range marks {
		if other, found := byCode[m.Code]; found && m.Kind == TidyOldSource {
			m.Fingerprints = other.Fingerprints + " " + m.Fingerprints
		}
		byCode[m.Code] = m
	}
	return byCode
}
