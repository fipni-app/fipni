package core

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// The invented pages the cut-offs were measured on. The scores measured then
// must come out here too.
const (
	tidyBase = `# Restarting the nightly backup
The nightly backup runs at 02:00 on the home server and copies the data folder to the second disk.
If it fails, the health page shows the error the next morning.
To run it again by hand, stop the timer, run the backup command as the backup user, and check the log.
The backup keeps fourteen copies; older ones are removed after a new one is checked.
Never restore over the live folder: restore into an empty folder and run the full check first.
Last checked by the agent on 2026-11-30 after the disk was replaced.`
	tidyOtherWords = `# Re-running the backup after a failure
Every night at two in the morning a job copies everything Fipni stores onto the spare drive.
A failed run is reported on the status page the following day.
Doing it manually means pausing the scheduler, starting the copy under the account made for backups, then reading what it logged.
Two weeks of copies are kept, and the oldest is dropped once the newest has been verified.
Do not put a restore on top of the running data; use a fresh folder and check it fully.`
	tidyDecisionA = `# Decision: use SQLite for the index
## What was decided
We keep the search index in SQLite, next to the pages.
## Why
It needs no server, it is one file, and full-text search is built in.
## Who decided and when
Maintainer, on 2026-12-01, in chat.
## What was rejected
A separate search server, because it is one more thing to run.`
	tidyDecisionB = `# Decision: back up every 24 hours
## What was decided
Scheduled backups run once a day and fourteen are kept.
## Why
Pages change slowly and a day of work is the most we accept losing.
## Who decided and when
Maintainer, on 2026-12-02, in chat.
## What was rejected
Hourly backups, because they fill the disk for little gain.`
	tidyUnrelated = `# Pancake recipe
Mix two eggs, a cup of flour and a cup of milk until smooth.
Let the batter rest for ten minutes, then cook on a hot pan with a little butter.
Turn each pancake once bubbles show on top, and serve warm with fruit.`
	tidyFact      = "The nightly backup keeps fourteen copies and removes older ones only after a new one is checked."
	tidyFactHost  = "# Disk notes\nThe second disk was replaced in November.\n" + tidyFact + "\nSMART tests run monthly on both disks."
	tidyChecklist = "# Server checklist\nUpdate the system on Sundays and reboot if the kernel changed.\n%s\nKeep the UPS battery under two years old."
)

func tidyNearLineAdded() string {
	return tidyBase + "\nThe second disk is formatted with ext4 and mounted at boot."
}

func tidyNearReworded() string {
	return strings.NewReplacer("runs at 02:00", "starts at 02:00", "If it fails", "When it fails",
		"To run it again by hand", "To rerun it by hand", "check the log", "read the log",
		"older ones are removed", "older copies are deleted").Replace(tidyBase)
}

func page(path, content string) store.Page {
	return store.Page{Record: store.Record{ID: "id-" + path, Path: path}, Content: content}
}

func pageScore(a, b string) float64 {
	return share(overlap(shingles(pageWords(page("a", a))), shingles(pageWords(page("b", b)))))
}

func bestSentence(a, b string) float64 {
	best := 0.0
	for _, x := range sentences(a) {
		for _, y := range sentences(b) {
			best = max(best, share(overlap(x.words, y.words)))
		}
	}
	return best
}

// The measured scores, case by case, and on which side of the cut-off each
// falls.
func TestTidyMeasuredCases(t *testing.T) {
	for _, c := range []struct {
		name     string
		a, b     string
		page     float64
		sentence float64
	}{
		{"near copy, one line added", tidyBase, tidyNearLineAdded(), 0.909, 1},
		{"near copy, lightly reworded", tidyBase, tidyNearReworded(), 0.686, 1},
		{"same facts in other words", tidyBase, tidyOtherWords, 0, 0.185},
		{"two decisions, same template", tidyDecisionA, tidyDecisionB, 0.095, 0.143},
		{"unrelated", tidyBase, tidyUnrelated, 0, 0.074},
		{"fact copied word for word", tidyFactHost, fmt.Sprintf(tidyChecklist, tidyFact), 0.288, 1},
		{"fact, a word and a number changed", tidyFactHost, fmt.Sprintf(tidyChecklist,
			"The nightly backup keeps 14 copies and removes older ones only once a new one is checked."), 0.155, 0.789},
		{"fact, a number changed", tidyFactHost, fmt.Sprintf(tidyChecklist,
			"The nightly backup keeps seven copies and removes older ones only after a new one is checked."), 0.218, 0.889},
		{"fact in other words", tidyFactHost, fmt.Sprintf(tidyChecklist,
			"Two weeks of nightly copies are kept; the oldest goes once the newest is verified."), 0, 0.148},
	} {
		if got := pageScore(c.a, c.b); got != c.page {
			t.Errorf("%s: page score %v, measured %v", c.name, got, c.page)
		}
		if got := bestSentence(c.a, c.b); got != c.sentence {
			t.Errorf("%s: best sentence %v, measured %v", c.name, got, c.sentence)
		}
	}
	// The cut-offs themselves, as the plan records them.
	if NearCopyAt != 0.5 || FactTwiceAt != 0.7 || nearCopyAtMilli != 500 || factTwiceAtMilli != 700 {
		t.Errorf("cut-offs %v %v %d %d", NearCopyAt, FactTwiceAt, nearCopyAtMilli, factTwiceAtMilli)
	}
}

// similarPairs indexes only the rarest elements of each set. Compared with
// checking every pair by hand, on many random sets, it finds exactly the
// same pairs: it misses none and invents none.
func TestSimilarPairsMissesNothing(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 40 {
		var sets [][]uint64
		for i := range 60 {
			n := 1 + r.IntN(12)
			var set []uint64
			for range n {
				set = append(set, uint64(r.IntN(25))) // few values, so many sets overlap
			}
			if i > 0 && r.IntN(4) == 0 { // and some near copies of the one before
				set = append(slices.Clone(sets[i-1]), uint64(r.IntN(25)))
			}
			slices.Sort(set)
			sets = append(sets, slices.Compact(set))
		}
		for _, at := range []int{nearCopyAtMilli, factTwiceAtMilli} {
			want := map[[2]int]bool{}
			for i := range sets {
				for j := i + 1; j < len(sets); j++ {
					if inter, union := overlap(sets[i], sets[j]); inter*1000 >= at*union {
						want[[2]int{i, j}] = true
					}
				}
			}
			got := map[[2]int]bool{}
			similarPairs(sets, at, func(i, j, inter, union int) {
				p := [2]int{i, j}
				if i >= j || got[p] {
					t.Fatalf("round %d: pair %v out of order or twice", round, p)
				}
				if in, all := overlap(sets[i], sets[j]); in != inter || all != union {
					t.Fatalf("round %d: pair %v handed %d of %d, not %d of %d", round, p, inter, union, in, all)
				}
				got[p] = true
			})
			if len(got) != len(want) {
				t.Fatalf("round %d at %d: %d pairs, checking every pair gives %d", round, at, len(got), len(want))
			}
			for p := range want {
				if !got[p] {
					t.Fatalf("round %d at %d: missed %v", round, at, p)
				}
			}
		}
	}
	// A pair exactly at the cut-off is in; just below it is out.
	pairs := func(sets [][]uint64) (n int) {
		similarPairs(sets, factTwiceAtMilli, func(int, int, int, int) { n++ })
		return n
	}
	if got := pairs([][]uint64{{1, 2, 3, 4, 5, 6, 7}, {1, 2, 3, 4, 5, 6, 7, 8, 9, 10}}); got != 1 { // 7 of 10
		t.Errorf("exactly 0.7 is not listed: %d", got)
	}
	if got := pairs([][]uint64{{1, 2, 3, 4, 5, 6}, {1, 2, 3, 4, 5, 6, 7, 8, 9}, {10}}); got != 0 { // 6 of 9
		t.Errorf("0.667 is listed: %d", got)
	}
}

// What counts as a fact: whole sentences of 8 words or more, from the text a
// page says, not its code, headings, comments or unfilled template parts.
func TestSentences(t *testing.T) {
	content := "# A heading of quite a few words that is not a fact at all\n\n" +
		"The first sentence is wrapped over\ntwo lines and stays one sentence. A short one.\n\n" +
		"```\nthis code block holds a long line of words that is not a fact\n```\n" +
		"~~~\nnor is this one, written with tildes and many words in it\n~~~\n" +
		"- A list item is its own block with eight or more words\n" +
		"- and the next item is another block with eight words or more\n" +
		"| A table row is a block too, with eight words or more | x |\n" +
		"<!-- Put where this came from in the page's sources, with the day it was checked. -->\n" +
		"<An option that was not chosen, and why not, left unfilled.>\n" +
		"Does a question count as one sentence with eight words? Yes! It does count when long enough to count.\n" +
		strings.Repeat("word ", 400)
	var got []string
	for _, s := range sentences(content) {
		got = append(got, s.text)
	}
	want := []string{
		"The first sentence is wrapped over two lines and stays one sentence.",
		"A list item is its own block with eight or more words",
		"and the next item is another block with eight words or more",
		"A table row is a block too, with eight words or more | x |",
		"Does a question count as one sentence with eight words?",
		"It does count when long enough to count.",
		strings.Repeat("word ", 59) + "word…",
	}
	if !slices.Equal(got, want) {
		t.Errorf("sentences:\n%q\nwant\n%q", got, want)
	}
	if n := len([]rune(want[len(want)-1])); n != maxFactRunes {
		t.Errorf("a long sentence is cut at %d characters, not %d", n, maxFactRunes)
	}
	// A comment is not part of what a page says, for near copies either.
	if words := strings.Join(pageWords(store.Page{Record: store.Record{Title: "Title"}, Content: "Text <!-- hidden\nnote --> more"}), " "); words != "title text more" {
		t.Errorf("page words: %q", words)
	}
	// Words are compared in small letters, without punctuation.
	if a, b := sentences("The Backup keeps FOURTEEN copies, always, every single day."), sentences("the backup keeps fourteen copies always every single day"); len(a) != 1 || len(b) != 1 || !slices.Equal(a[0].words, b[0].words) {
		t.Errorf("case or punctuation counts: %v %v", a, b)
	}
}

// Orphans: no other page in use links to them, by path or an old path. A
// page linking to itself, or a link from a page in the trash, does not
// count. The least recently changed come first.
func TestTidyOrphans(t *testing.T) {
	// Not about the brake, and it makes more pages than the brake allows.
	s := newService(t, approvalsOff, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "first", "Links to [itself](/first).")
	s.mustCreate(t, "alice", "self", "Links only to [itself](/self).")
	s.mustCreate(t, "alice", "linked", "No links.")
	s.mustCreate(t, "alice", "moved", "No links.")
	s.mustCreate(t, "alice", "hub", "See [linked](/linked) and [moved](/moved).")
	if _, err := s.Move("alice", "moved", 1, "elsewhere/moved"); err != nil {
		t.Fatal(err)
	}
	// The hub's link was fixed by the move; one written later with the old
	// path still reaches the page.
	s.mustCreate(t, "alice", "old-link", "See [it](/moved) and [first](/first).")
	s.mustCreate(t, "alice", "gone", "Links to [hub](/hub) and [old-link](/old-link).")
	if _, err := s.Delete("alice", "gone", 1); err != nil {
		t.Fatal(err)
	}
	r, err := s.Tidy("alice", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// "first" is linked from old-link; "self" only from itself; hub and
	// old-link only from the page in the trash.
	if got := paths(r.Orphans); !slices.Equal(got, []string{"self", "hub", "old-link"}) || r.OrphansTotal != 3 {
		t.Errorf("orphans %v of %d", got, r.OrphansTotal)
	}

	// At most maxTidy, with the total, least recently changed first.
	for i := range maxTidy + 2 {
		s.mustCreate(t, "alice", fmt.Sprintf("many-%02d", i), "Alone.")
	}
	// The move fixed the hub's link, so the hub is at version 2. Changed now,
	// it links to nothing, so "linked" is an orphan too, and the oldest.
	if _, err := s.Update("alice", "hub", 2, store.Change{Content: str("Changed, linking to nothing.")}); err != nil {
		t.Fatal(err)
	}
	r, _ = s.Tidy("alice", time.Now())
	if r.OrphansTotal != maxTidy+6 || len(r.Orphans) != maxTidy || !slices.Equal(paths(r.Orphans[:4]), []string{"self", "linked", "old-link", "many-00"}) {
		t.Errorf("%d of %d, first %v", len(r.Orphans), r.OrphansTotal, paths(r.Orphans[:4]))
	}
	for _, o := range r.Orphans {
		if o.Path == "hub" {
			t.Error("the most recently changed page is listed, though maxTidy older ones are left out")
		}
	}
}

// With the most days the settings take, a to-do made just now is not stale: the
// sum still fits in the time Go counts with.
func TestTidyMostStaleDays(t *testing.T) {
	s := newService(t, approvalsOff, func(c *config.Config) { c.TodoStaleDays = config.MaxTodoStaleDays })
	s.joinAll(t, "alice", "bob")
	if _, err := s.AddTodo("alice", NewTodo{Title: "new"}); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Tidy("bob", time.Now()); err != nil || len(r.StaleTodos) != 0 {
		t.Errorf("%+v %v", r.StaleTodos, err)
	}
}

// Stale to-dos: unfinished (open or taken) and not changed for more than
// todo_stale_days days, the oldest change first.
func TestTidyStaleTodos(t *testing.T) {
	s := newService(t, approvalsOff, func(c *config.Config) { c.TodoStaleDays = 10; c.BrakeWindow = "off" })
	s.joinAll(t, "alice", "bob")
	add := func(title string) int64 {
		v, err := s.AddTodo("alice", NewTodo{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	open, taken, done, cancelled := add("open"), add("taken"), add("done"), add("cancelled")
	for _, step := range []struct {
		id     int64
		who    string
		action string
	}{{taken, "bob", "take"}, {done, "bob", "done"}, {cancelled, "alice", "cancel"}} {
		if _, err := s.UpdateTodo(step.who, step.id, step.action, ""); err != nil {
			t.Fatal(err)
		}
	}
	titles := func(r TidyReport) []string {
		var out []string
		for _, todo := range r.StaleTodos {
			out = append(out, fmt.Sprintf("%s %d", todo.Title, todo.Days))
		}
		return out
	}
	now := time.Now()
	if r, _ := s.Tidy("bob", now.Add(9*24*time.Hour)); len(r.StaleTodos) != 0 || r.StaleTodosTotal != 0 || r.TodoStaleDays != 10 {
		t.Errorf("after 9 days: %v, %d, setting %d", titles(r), r.StaleTodosTotal, r.TodoStaleDays)
	}
	// open was last changed when made; taken a moment later, when taken:
	// the oldest change first. (That a later change makes a to-do fresh
	// again is the store's "changed before", tested with a clock there.)
	r, err := s.Tidy("bob", now.Add(11*24*time.Hour))
	if err != nil || !slices.Equal(titles(r), []string{"open 11", "taken 11"}) || r.StaleTodosTotal != 2 ||
		r.StaleTodos[0].ID != open || r.StaleTodos[1].ID != taken {
		t.Errorf("after 11 days: %v, %d, %v", titles(r), r.StaleTodosTotal, err)
	}
	// At most maxTidy, with the total.
	for i := range maxTidy {
		add(fmt.Sprintf("more %d", i))
	}
	r, _ = s.Tidy("bob", now.Add(11*24*time.Hour))
	if len(r.StaleTodos) != maxTidy || r.StaleTodosTotal != maxTidy+2 || r.StaleTodos[0].ID != open {
		t.Errorf("%d listed of %d", len(r.StaleTodos), r.StaleTodosTotal)
	}
}

// Old sources are M9's rule, and since step 5 the health page shows the
// tidy-up check itself: an agent asking gets exactly what the page shows.
func TestTidyOldSourcesAreTheHealthPages(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.SourceMaxAgeDays = 30 })
	s.joinAll(t, "alice")
	for i, src := range [][]store.Source{
		{{From: "the manual", Checked: "2025-01-15"}, {From: "no date"}},
		{{From: "last week", Checked: time.Now().AddDate(0, 0, -7).Format(sourceDateShape)}},
		{{From: "older", Checked: "2024-06-01"}},
	} {
		if _, err := s.Create("alice", NewPage{Path: fmt.Sprintf("p%d", i), Title: "T", Content: "x", Sources: src}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	health, err := s.PersonHealth(now)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Tidy("alice", now)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r, health.Tidy) || r.OldSourcesTotal != 2 || r.SourceMaxAgeDays != 30 ||
		r.OldSources[0].Source.From != "older" || r.OldSources[1].Source.From != "the manual" {
		t.Errorf("tidy %+v\nhealth %+v", r, health.Tidy)
	}
}

// Near copies and facts written twice, by words, through the service: a near
// copy is listed once, as a near copy, not again for each sentence it shares.
func TestTidyNearCopiesAndFacts(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "backup/restart", tidyBase)
	s.mustCreate(t, "bob", "notes/copy", tidyNearLineAdded())
	s.mustCreate(t, "alice", "backup/other-words", tidyOtherWords)
	s.mustCreate(t, "alice", "disks", tidyFactHost)
	s.mustCreate(t, "bob", "checklist", fmt.Sprintf(tidyChecklist, tidyFact))
	s.mustCreate(t, "bob", "pancakes", tidyUnrelated)
	r, err := s.Tidy("bob", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if r.NearCopiesTotal != 1 || len(r.NearCopies) != 1 {
		t.Fatalf("near copies: %+v", r.NearCopies)
	}
	// The pages are saved with the title "T", which both share.
	if n := r.NearCopies[0]; n.A.Path != "backup/restart" || n.B.Path != "notes/copy" || !n.ByWords || n.ByMeaning || n.Words < 0.9 {
		t.Errorf("near copy: %+v", n)
	}
	if r.FactsTwiceTotal != 1 || len(r.FactsTwice) != 1 {
		t.Fatalf("facts: %+v", r.FactsTwice)
	}
	if f := r.FactsTwice[0]; fmt.Sprint(paths(f.Pages)) != "[checklist disks]" || f.WordingsTotal != 1 || f.LeastAlike != 1 ||
		!slices.Equal(f.Wordings, []string{tidyFact}) {
		t.Errorf("fact: %+v", f)
	}
	if r.Meaning || r.MeaningWaiting != 0 {
		t.Errorf("the helper is off, but: %v %d", r.Meaning, r.MeaningWaiting)
	}
}

func startHere(topic, extra string) string {
	return "# " + topic + ": start here\n\n" +
		"This page is the starting point for " + topic + ". Read the pages linked below before you change anything.\n\n" +
		"## What this covers\nHow " + topic + " works on this computer, and where the details live.\n\n" +
		"## Start with\n- The overview of " + topic + "\n- The how-to for " + topic + "\n\n" +
		"## If something is wrong\nCheck the health page, then the activity log, and ask before you change anything.\n" + extra
}

// Two sibling starter pages that share an outline and differ in a few topic
// words are not near copies, and the outline sentences they share are not
// facts written twice. A real copy, and a fact copied onto two otherwise
// different pages, are still listed. A warning already dismissed stays hidden.
func TestTidyQuieterStarterPages(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "backups/start-here", startHere("Backups", ""))
	s.mustCreate(t, "alice", "network/start-here", startHere("Network", ""))
	s.mustCreate(t, "alice", "backup/restart", tidyBase)
	s.mustCreate(t, "alice", "notes/copy", tidyNearLineAdded())
	s.mustCreate(t, "alice", "disks", tidyFactHost)
	s.mustCreate(t, "alice", "checklist", fmt.Sprintf(tidyChecklist, tidyFact))

	r, err := s.Tidy("alice", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if r.NearCopiesTotal != 1 || len(r.NearCopies) != 1 || r.NearCopies[0].A.Path != "backup/restart" || r.NearCopies[0].B.Path != "notes/copy" {
		t.Errorf("near copies: %+v", r.NearCopies)
	}
	if r.FactsTwiceTotal != 1 || len(r.FactsTwice) != 1 || fmt.Sprint(paths(r.FactsTwice[0].Pages)) != "[checklist disks]" {
		t.Errorf("facts: %+v", r.FactsTwice)
	}

	if !newSwaps(nil).swapped(page("backups/start-here", startHere("Backups", "")), page("network/start-here", startHere("Network", ""))) {
		t.Error("sibling start-here pages were not seen as a topic swap")
	}
	if newSwaps(nil).swapped(page("a", tidyBase), page("b", tidyNearLineAdded())) {
		t.Error("a real near copy was seen as a topic swap")
	}
	if newSwaps(nil).swapped(page("a", tidyBase), page("b", tidyNearReworded())) {
		t.Error("a reworded near copy was seen as a topic swap")
	}

	// A dismissal of a warning that is still listed keeps its code and stays
	// hidden: the new filter does not change how dismissals match.
	near := r.NearCopies[0].Code()
	fact := r.FactsTwice[0].Code()
	if _, err := DismissTidy(s.store.Access, dir, settings, []string{near, fact}, time.Now()); err != nil {
		t.Fatal(err)
	}
	hidden, err := s.Tidy("alice", time.Now())
	if err != nil || hidden.NearCopiesTotal != 0 || hidden.FactsTwiceTotal != 0 || hidden.Dismissed != 2 {
		t.Errorf("after dismiss: near %d facts %d dismissed %d, %v", hidden.NearCopiesTotal, hidden.FactsTwiceTotal, hidden.Dismissed, err)
	}
	if _, err := UndismissTidy(s.store.Access, []string{near, fact}); err != nil {
		t.Fatal(err)
	}
	shown, err := s.Tidy("alice", time.Now())
	if err != nil || shown.NearCopiesTotal != 1 || shown.NearCopies[0].Code() != near || shown.FactsTwiceTotal != 1 || shown.FactsTwice[0].Code() != fact {
		t.Errorf("after undismiss: %+v %v", shown, err)
	}
}

// A copy of a page in which a fact was then edited (02:00 to 03:00) is still a
// near copy, though it differs from its source in only a word or two: those
// words are not the topic of either page, so this is not two sibling starter
// pages. The sibling starter pages beside it stay quiet. (Open question 45.)
func TestTidyEditedCopyIsStillListed(t *testing.T) {
	s, _, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "backups/start-here", startHere("Backups", ""))
	s.mustCreate(t, "alice", "network/start-here", startHere("Network", ""))
	s.mustCreate(t, "alice", "backup/restart", tidyBase)
	s.mustCreate(t, "alice", "notes/restart-copy", strings.Replace(tidyBase, "02:00", "03:00", 1))

	r, err := s.Tidy("alice", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if r.NearCopiesTotal != 1 || len(r.NearCopies) != 1 {
		t.Fatalf("near copies: %+v", r.NearCopies)
	}
	if n := r.NearCopies[0]; n.A.Path != "backup/restart" || n.B.Path != "notes/restart-copy" || !n.ByWords {
		t.Errorf("near copy: %+v", n)
	}
	// The sentences the two share are part of the near copy, and the
	// starter pages' outline is not a fact: nothing is listed twice.
	if r.FactsTwiceTotal != 0 {
		t.Errorf("facts: %+v", r.FactsTwice)
	}

	// The same rule, pair by pair: only words that name each page's topic
	// may differ. The topic may be in the first heading or the last path part.
	edited := func(pairs ...string) store.Page {
		return page("notes/restart-copy", strings.NewReplacer(pairs...).Replace(tidyBase))
	}
	for _, c := range []struct {
		name    string
		a, b    store.Page
		swapped bool
	}{
		{"an exact copy", page("a", tidyBase), page("b", tidyBase), false},
		{"one time edited", page("backup/restart", tidyBase), edited("02:00", "03:00"), false},
		{"a time and a count edited", page("backup/restart", tidyBase), edited("02:00", "03:00", "fourteen", "seven"), false},
		{"a name edited", page("backup/restart", tidyBase), edited("home server", "spare server"), false},
		{"a topic word in the heading", page("x/a", startHere("Backups", "")), page("y/b", startHere("Network", "")), true},
		{"a topic word in the path only", page("ops/backups", strings.ReplaceAll(startHere("Backups", ""), "# Backups: start here", "# Start here")),
			page("ops/network", strings.ReplaceAll(startHere("Network", ""), "# Network: start here", "# Start here")), true},
		{"the topic word on one side only", page("x/a", startHere("Backups", "")),
			page("y/b", strings.ReplaceAll(startHere("Network", ""), "# Network: start here", "# Start here")), false},
	} {
		if got := newSwaps(nil).swapped(c.a, c.b); got != c.swapped {
			t.Errorf("%s: topicSwapped = %v, want %v", c.name, got, c.swapped)
		}
	}
}

// Sibling starter pages differ in at most 4 words on each side
// (topicSwapWords), even when every one of those words is the topic. Here the
// topics are long titles: 4 words each are siblings, 5 words each are not.
func TestTidyTopicSwapIsAFewWords(t *testing.T) {
	four := newSwaps(nil).swapped(page("a/start-here", startHere("Photo library backups disk", "")),
		page("b/start-here", startHere("Music archive copies drive", "")))
	five := newSwaps(nil).swapped(page("a/start-here", startHere("Nightly photo library backups disk", "")),
		page("b/start-here", startHere("Weekly music archive copies drive", "")))
	if !four {
		t.Error("pages that differ in 4 topic words on each side were not seen as a topic swap")
	}
	if five {
		t.Error("pages that differ in 5 words on each side were seen as a topic swap")
	}
}

// Two pages whose only different words are their topics are still not
// siblings when the rest is not nearly the same: once the topic words are set
// aside they must be at least 0.95 alike (topicSwapSame). Here the second page
// adds a line made of words the first already has, in another order.
func TestTidyTopicSwapNeedsTheRestAlike(t *testing.T) {
	a := page("backups/start-here", startHere("Backups", ""))
	same := page("network/start-here", startHere("Network", ""))
	jumbled := page("network/start-here", startHere("Network",
		"\nAnything change before below linked pages the read, log activity the then page health the check."))
	if only, _ := uniqueWords(pageWords(jumbled), pageWords(same)); len(only) != 0 {
		t.Fatalf("the added line brings new words: %v", only)
	}
	if !newSwaps(nil).swapped(a, same) {
		t.Fatal("sibling start-here pages were not seen as a topic swap")
	}
	if newSwaps(nil).swapped(a, jumbled) {
		t.Error("pages that differ in more than their topic were seen as a topic swap")
	}
}

// With the AI helper on, its pairs of pages that look alike are added to the
// near copies, marked as found by meaning; a pair found both ways is listed
// once. The word results are the same as with the helper off, and pages it
// has not counted yet are counted as waiting.
func TestTidyByMeaning(t *testing.T) {
	model, _ := fakeModel(t, nil)
	s, _ := withAI(t, model.URL)
	s.mustJoin(t, "bot")
	save := func(path, content string, numbers ...float32) {
		t.Helper()
		r := s.mustCreate(t, "bot", path, content)
		if numbers != nil {
			if err := s.store.SaveAIVector(store.AIVector{PageID: r.ID, Hash: r.Hash, Model: s.ai.Load().Model(), Numbers: numbers, Characters: 1, Chunks: []store.AIChunk{{HeadingAt: -1, Numbers: numbers}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	save("a/words-and-meaning", tidyBase, 1, 0)
	save("b/words-and-meaning", tidyNearLineAdded(), 1, 0)
	// c and d share a fact: alike by meaning, they must still be listed
	// as a fact written twice, as they are with the helper off.
	save("c/meaning-only", tidyOtherWords+"\n\n"+tidyFact, 0, 1)
	save("d/meaning-only", tidyUnrelated+"\n\n"+tidyFact, 0, 1)
	save("e/not-counted", tidyNearReworded())
	r, err := s.Tidy("bot", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range r.NearCopies {
		got = append(got, fmt.Sprintf("%s %s words %v %v meaning %v %v", n.A.Path, n.B.Path, n.Words, n.ByWords, n.Meaning, n.ByMeaning))
	}
	// The words' scores differ a little from the measured ones: each page
	// here also has the title "T".
	want := []string{
		"a/words-and-meaning b/words-and-meaning words 0.91 true meaning 1 true",
		"c/meaning-only d/meaning-only words 0.097 false meaning 1 true",
		"a/words-and-meaning e/not-counted words 0.689 true meaning 0 false",
		"b/words-and-meaning e/not-counted words 0.636 true meaning 0 false",
	}
	if !slices.Equal(got, want) || r.NearCopiesTotal != 4 || !r.Meaning || r.MeaningWaiting != 1 {
		t.Errorf("near copies:\n%s\nwant\n%s\ntotal %d, meaning %v, waiting %d", strings.Join(got, "\n"), strings.Join(want, "\n"),
			r.NearCopiesTotal, r.Meaning, r.MeaningWaiting)
	}

	// The same pages with the helper off: the same pairs by words.
	off := newService(t, approvalsOff)
	off.mustJoin(t, "bot")
	for _, n := range []struct{ path, content string }{{"a/words-and-meaning", tidyBase}, {"b/words-and-meaning", tidyNearLineAdded()},
		{"c/meaning-only", tidyOtherWords + "\n\n" + tidyFact}, {"d/meaning-only", tidyUnrelated + "\n\n" + tidyFact},
		{"e/not-counted", tidyNearReworded()}} {
		off.mustCreate(t, "bot", n.path, n.content)
	}
	plain, _ := off.Tidy("bot", time.Now())
	var byWords []string
	for _, n := range r.NearCopies {
		if n.ByWords {
			byWords = append(byWords, fmt.Sprintf("%s %s %v", n.A.Path, n.B.Path, n.Words))
		}
	}
	var offWords []string
	for _, n := range plain.NearCopies {
		offWords = append(offWords, fmt.Sprintf("%s %s %v", n.A.Path, n.B.Path, n.Words))
	}
	facts := func(list []FactTwice) (out []string) {
		for _, f := range list {
			out = append(out, fmt.Sprintf("%v %v %v", paths(f.Pages), f.LeastAlike, f.Wordings))
		}
		return out
	}
	if !slices.Equal(byWords, offWords) || plain.Meaning || !slices.Equal(facts(plain.FactsTwice), facts(r.FactsTwice)) ||
		r.FactsTwiceTotal != 1 || r.FactsTwice[0].Pages[0].Path != "c/meaning-only" {
		t.Errorf("helper on, by words: %v\nhelper off: %v\nfacts on: %v\nfacts off: %v", byWords, offWords, facts(r.FactsTwice), facts(plain.FactsTwice))
	}
}

// Two pages that share two sentences are one entry, which shows the closer
// pair, whichever was found first.
//
// Since M13 (finding 7) each fact is its own warning: two facts on the same
// two pages are two warnings, each with its own code, the same words first.
func TestFactsTwiceShowsTheClosest(t *testing.T) {
	other := "The router restarts itself on the first Monday of every month at night."
	near := "The nightly backup keeps 14 copies and removes older ones only once a new one is checked."
	// Each page has plenty of its own, so they are not near copies.
	a := page("a", tidyUnrelated+"\n\n"+tidyFact+" "+other)
	b := page("b", tidyDecisionA+"\n\n"+near+" "+other)
	r := tidyOf(tidyInput{pages: []store.Page{a, b}, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	if r.FactsTwiceTotal != 2 || len(r.FactsTwice) != 2 {
		t.Fatalf("facts: %+v", r.FactsTwice)
	}
	same, reworded := r.FactsTwice[0], r.FactsTwice[1]
	if same.LeastAlike != 1 || !slices.Equal(same.Wordings, []string{other}) || same.WordingsTotal != 1 {
		t.Errorf("the same words: %+v", same)
	}
	if reworded.LeastAlike >= 1 || reworded.LeastAlike < FactTwiceAt || reworded.WordingsTotal != 2 ||
		!slices.Contains(reworded.Wordings, tidyFact) || !slices.Contains(reworded.Wordings, near) {
		t.Errorf("reworded: %+v", reworded)
	}
	for _, f := range r.FactsTwice {
		if fmt.Sprint(paths(f.Pages)) != "[a b]" {
			t.Errorf("pages: %v", paths(f.Pages))
		}
	}
	if same.Code() == reworded.Code() {
		t.Errorf("two facts on the same pages share the code %s", same.Code())
	}
}

// At most maxTidy near copies and facts written twice, with the totals.
func TestTidyListsAtMost50(t *testing.T) {
	var pages []store.Page
	for i := range 12 { // 12 copies of one page: 66 pairs
		pages = append(pages, page(fmt.Sprintf("copy/%02d", i), tidyBase))
	}
	r := tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	if r.NearCopiesTotal != 66 || len(r.NearCopies) != maxTidy || r.FactsTwiceTotal != 0 {
		t.Errorf("near copies %d of %d, facts %d", len(r.NearCopies), r.NearCopiesTotal, r.FactsTwiceTotal)
	}
	// 60 facts, each on 2 otherwise different pages, and 52 lines, each on
	// 5 of them.
	pages = nil
	for i := range 120 + 52*5 {
		var own []string
		for k := range 60 {
			own = append(own, fmt.Sprintf("w%dx%d", i, k))
		}
		line := ownLine(fmt.Sprintf("f%d", i/2))
		if i >= 120 {
			line = ownLine(fmt.Sprintf("b%d", (i-120)/5))
		}
		pages = append(pages, page(fmt.Sprintf("fact/%03d", i), strings.Join(own, " ")+"\n\n"+line))
	}
	r = tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	if r.FactsTwiceTotal != 60 || len(r.FactsTwice) != maxTidy || r.BoilerplateTotal != 52 || len(r.Boilerplate) != maxTidy ||
		r.NearCopiesTotal != 0 {
		t.Errorf("facts %d of %d, boilerplate %d of %d, near copies %d", len(r.FactsTwice), r.FactsTwiceTotal,
			len(r.Boilerplate), r.BoilerplateTotal, r.NearCopiesTotal)
	}
}

// ownLine is a sentence of 8 words that no other name's line shares.
func ownLine(name string) string {
	var words []string
	for _, w := range []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel"} {
		words = append(words, name+w)
	}
	return strings.Join(words, " ") + "."
}

// Only an agent whose key can read pages may run the check: an agent without
// the right, a revoked one and a stranger are refused, and nothing is read.
func TestTidyNeedsTheRightToReadPages(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "gone")
	s.joinWith(t, "names-only", RightSecretNames)
	s.joinWith(t, "reader", RightPagesRead)
	if _, err := s.store.Revoke("gone"); err != nil {
		t.Fatal(err)
	}
	ran := 0
	tidyPause = func() { ran++ }
	t.Cleanup(func() { tidyPause = nil })
	_, err := s.Tidy("names-only", time.Now())
	want(t, err, ErrNoRight)
	for _, who := range []string{"gone", "stranger", "", store.Person} {
		if _, err := s.Tidy(who, time.Now()); err == nil {
			t.Errorf("%q may run the check", who)
		}
	}
	if ran != 0 {
		t.Errorf("a refused agent ran the check %d times", ran)
	}
	if _, err := s.Tidy("reader", time.Now()); err != nil || ran != 1 {
		t.Errorf("a key that can read pages: %v, ran %d", err, ran)
	}
}

// A page whose file was spoilt or removed outside Fipni is checked by the copy
// that Fipni saved of it (the check at startup reports the file).
func TestTidyReadsAPageWhoseFileIsSpoilt(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, config.Default())
	s.joinAll(t, "alice")
	old := []store.Source{{From: "the manual", Checked: "2020-01-01"}}
	for _, path := range []string{"good", "spoilt", "removed"} {
		if _, err := s.Create("alice", NewPage{Path: path, Title: "T", Content: "Alone.", Sources: old}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "spoilt.md"), []byte("by hand"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "pages", "removed.md")); err != nil {
		t.Fatal(err)
	}
	r, err := s.Tidy("alice", time.Now())
	if err != nil {
		t.Fatalf("one spoilt page stops the check: %v", err)
	}
	var sources []string
	for _, old := range r.OldSources {
		sources = append(sources, old.Page.Path)
	}
	all := []string{"good", "removed", "spoilt"}
	slices.Sort(sources)
	if got := paths(r.Orphans); len(got) != 3 || !slices.Equal(sources, all) {
		t.Errorf("orphans %v, old sources %v, want %v in both", got, sources, all)
	}
}

// The check only reads: after it, every page, to-do and log line is as it
// was.
func TestTidyChangesNothing(t *testing.T) {
	s := newService(t, approvalsOff, func(c *config.Config) { c.TodoStaleDays = 1 })
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "a", tidyBase)
	s.mustCreate(t, "alice", "b", tidyNearLineAdded())
	if _, err := s.AddTodo("alice", NewTodo{Title: "old"}); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		pages, _ := s.store.Texts()
		todos, _, _ := s.store.Todos(store.TodoQuery{})
		log, _ := s.store.Activity("", 1000)
		return fmt.Sprint(pages, todos, log)
	}
	before := snapshot()
	r, err := s.Tidy("alice", time.Now().Add(48*time.Hour))
	if err != nil || r.NearCopiesTotal != 1 || r.StaleTodosTotal != 1 {
		t.Fatalf("the check found nothing to test with: %+v, %v", r, err)
	}
	if after := snapshot(); after != before {
		t.Errorf("the check changed something:\nbefore %s\nafter  %s", before, after)
	}
}

// One check at a time: asking while one is under way waits for it and gets
// its report; nothing is kept, so the next ask runs again.
func TestTidyRunsOneAtATime(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "a", "Alone.")
	var runs atomic.Int64
	release := make(chan struct{})
	tidyPause = func() {
		runs.Add(1)
		<-release
	}
	t.Cleanup(func() { tidyPause = nil })
	var wg sync.WaitGroup
	reports := make([]TidyReport, 2)
	for i := range 2 {
		wg.Go(func() {
			var err error
			if reports[i], err = s.Tidy("alice", time.Now()); err != nil {
				t.Error(err)
			}
		})
		for i == 0 && runs.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
	}
	time.Sleep(50 * time.Millisecond) // time for a second run to start, were there one
	if n := runs.Load(); n != 1 {
		t.Errorf("%d checks ran at once", n)
	}
	close(release)
	wg.Wait()
	if runs.Load() != 1 || reports[0].OrphansTotal != 1 || fmt.Sprint(reports[0]) != fmt.Sprint(reports[1]) {
		t.Errorf("runs %d, reports %+v and %+v", runs.Load(), reports[0], reports[1])
	}
	if _, err := s.Tidy("alice", time.Now()); err != nil || runs.Load() != 2 {
		t.Errorf("a later ask did not run again: %d, %v", runs.Load(), err)
	}
}

// 5,000 pages of made-up text, about 1.9 million words, with planted copies:
// the check finds exactly those, and how long it takes is written to the test
// log (go test -v -run TestTidy5000Pages ./internal/core/). The time limit
// is loose on purpose: it is there to catch a return to comparing every
// pair, which takes far longer, not to measure.
func TestTidy5000Pages(t *testing.T) {
	r := rand.New(rand.NewPCG(5000, 1))
	words := make([]string, 20000)
	for i := range words {
		words[i] = fmt.Sprintf("w%d", i)
	}
	// A few words are very common and most are rare, as in real text.
	zipf := rand.NewZipf(r, 1.1, 1, uint64(len(words)-1))
	line := func() string {
		var out []string
		for range 8 + r.IntN(18) {
			out = append(out, words[zipf.Uint64()])
		}
		return strings.Join(out, " ") + "."
	}
	pages := make([]store.Page, 5000)
	for i := range pages {
		var lines []string
		for range 5 + r.IntN(36) {
			lines = append(lines, line())
		}
		pages[i] = page(fmt.Sprintf("p/%04d", i), strings.Join(lines, "\n\n"))
	}
	// 20 near copies (the whole page and one line more) and 50 copied
	// sentences, each on pages of their own.
	for i := range 20 {
		pages[4000+i].Content = pages[i].Content + "\n\n" + line()
	}
	for i := range 50 {
		pages[3000+i].Content += "\n\n" + strings.SplitN(pages[100+i].Content, "\n\n", 2)[0]
	}
	totalWords := 0
	for _, p := range pages {
		totalWords += len(wordsOf(p.Content))
	}
	start := time.Now()
	report := tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	took := time.Since(start)
	t.Logf("5,000 pages, %d words: %v; %d near copies, %d facts written twice", totalWords, took,
		report.NearCopiesTotal, report.FactsTwiceTotal)
	if report.NearCopiesTotal != 20 {
		t.Errorf("found %d near copies, planted 20", report.NearCopiesTotal)
	}
	for _, n := range report.NearCopies {
		var a, b int
		fmt.Sscanf(n.A.Path+" "+n.B.Path, "p/%d p/%d", &a, &b)
		if b != a+4000 {
			t.Errorf("a near copy that was not planted: %s %s", n.A.Path, n.B.Path)
		}
	}
	// Made-up sentences of very common words also share 7 words in 10 now
	// and then, so there are more than the 50 planted; the planted ones are
	// copied whole, so they come first.
	if report.FactsTwiceTotal < 50 || len(report.FactsTwice) != maxTidy {
		t.Errorf("%d facts twice listed of %d, planted 50", len(report.FactsTwice), report.FactsTwiceTotal)
	}
	for _, f := range report.FactsTwice {
		var a, b int
		fmt.Sscanf(f.Pages[0].Path+" "+f.Pages[len(f.Pages)-1].Path, "p/%d p/%d", &a, &b)
		if len(f.Pages) != 2 || b != a+2900 || f.LeastAlike != 1 {
			t.Errorf("listed before a planted fact: %v %v", paths(f.Pages), f.LeastAlike)
		}
	}
	// Under -race the check is several times slower, and on a small shared
	// machine (GitHub's Linux runner) it went past 30 seconds; the time is
	// still logged above.
	if took > 30*time.Second && !raceEnabled {
		t.Errorf("took %v", took)
	}
}

// Sibling starter pages read alike to the AI helper too, so its pair of them
// is no near copy by meaning either. Its other pairs are still listed: two
// different pages, and two empty pages with other titles, which share no word
// and so no outline.
func TestTidyHelperPairsSkipSiblingStarterPages(t *testing.T) {
	backups := page("backups/start-here", startHere("Backups", ""))
	network := page("network/start-here", startHere("Network", ""))
	other := page("garden/water", "Water the tomatoes on Fridays, after the sun is down.")
	at, base := page("at", ""), page("base", "")
	at.Title, base.Title = "at", "base"
	pages := []store.Page{backups, network, other, at, base}
	got := nearCopies(pages, []alikePair{{backups.ID, network.ID, 0.99}, {backups.ID, other.ID, 0.95}, {at.ID, base.ID, 0.9}}, newSwaps(pages))
	var listed []string
	for _, n := range got {
		listed = append(listed, fmt.Sprintf("%s+%s meaning=%v words=%v", n.A.Path, n.B.Path, n.ByMeaning, n.ByWords))
	}
	want := []string{"backups/start-here+garden/water meaning=true words=false", "at+base meaning=true words=false"}
	if fmt.Sprint(listed) != fmt.Sprint(want) {
		t.Errorf("near copies:\n got %v\nwant %v", listed, want)
	}
}
