package core

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// These tests are about the moment between two steps of one change. First the
// rules are checked on a page: who owns it, and whether a person must approve.
// Then the change is saved. Another request can come in between the two.
// beforeSave lets a test be that other request, at exactly that moment.

// arrive makes do run once, just before the n-th save from now on.
func (s *Service) arrive(n int, do func()) {
	saves := 0
	s.beforeSave = func() {
		if saves++; saves == n {
			do()
		}
	}
}

// swap is what arrives in these tests: the page at a path moves away, and a
// page of bob's, at the same revision, takes that path. Each agent moves only
// a page of its own, which needs nobody's approval.
func (s *Service) swap(t *testing.T, owner, at string, revision int, bobs string) func() {
	return func() {
		t.Helper()
		if _, err := s.Move(owner, at, revision, "elsewhere/"+strings.ReplaceAll(at, "/", "-")); err != nil {
			t.Errorf("moving the page away: %v", err)
		}
		if _, err := s.Move("bob", bobs, revision, at); err != nil {
			t.Errorf("moving bob's page there: %v", err)
		}
	}
}

// asBobLeftIt checks that bob's page is at a path exactly as he left it.
func (s *Service) asBobLeftIt(t *testing.T, at string, bobs store.Record, content string) {
	t.Helper()
	got, err := s.read(at)
	if err != nil {
		t.Fatalf("%s: %v", at, err)
	}
	if got.ID != bobs.ID || got.Revision != bobs.Revision || got.Content != content || got.Owner != "bob" ||
		got.UpdatedBy != "bob" || got.Hash != bobs.Hash {
		t.Errorf("bob's page at %s is not as he left it: %+v", at, got.Page)
	}
	if open, err := s.store.Approvals(true, 10); err != nil || len(open) != 0 {
		t.Errorf("requests waiting: %v %v", open, err)
	}
}

// A change is saved on the page its rules were checked on, or not at all.
// alice changes a page of her own, which nobody has to approve. Before the
// change is saved, that page leaves its path and bob's page takes it. alice
// is told that the page changed, and bob's page stays exactly as it was.
func TestAChangeIsForThePageItsRulesWereCheckedOn(t *testing.T) {
	actions := map[string]func(s *Service) error{
		"update": func(s *Service) error {
			_, err := s.Update("alice", "notes/p", 1, store.Change{Content: str("alice's new text")})
			return err
		},
		"update with owners": func(s *Service) error {
			_, err := s.Update("alice", "notes/p", 1, store.Change{Content: str("alice's new text"), Owner: str("alice"), BackupOwner: str("")})
			return err
		},
		"delete": func(s *Service) error {
			_, err := s.Delete("alice", "notes/p", 1)
			return err
		},
		"move": func(s *Service) error {
			_, err := s.Move("alice", "notes/p", 1, "notes/q")
			return err
		},
	}
	for name, act := range actions {
		t.Run(name, func(t *testing.T) {
			s := newService(t)
			s.joinAll(t, "alice", "bob")
			mine := s.mustCreate(t, "alice", "notes/p", "alice's text")
			bobs := s.mustCreate(t, "bob", "notes/bobs", "bob's text")
			s.arrive(1, s.swap(t, "alice", "notes/p", 1, "notes/bobs"))

			err := act(s)
			want(t, err, store.ErrOtherPage)
			if code := ErrorCode(err); code != "revision_conflict" {
				t.Errorf("code %q: %v", code, err)
			}
			logged := strings.Fields(name)[0]
			if got := s.lastLog(t); !strings.HasPrefix(got, "alice refused "+logged+" notes/p revision_conflict: ") {
				t.Errorf("log: %s", got)
			}
			s.asBobLeftIt(t, "notes/p", bobs.Record, "bob's text")
			if got, err := s.read("elsewhere/notes-p"); err != nil || got.ID != mine.ID || got.Revision != 1 || got.Content != "alice's text" {
				t.Errorf("alice's page: %+v %v", got.Page, err)
			}
			if _, err := s.store.Get("notes/q"); err == nil {
				t.Error("a page is at notes/q")
			}
		})
	}
}

// The same holds for the link fixes that follow a move: each is saved on the
// page whose links were read, or not at all, and the page left alone is
// listed as not fixed.
func TestALinkFixIsForThePageWhoseLinksWereRead(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "tools/rake", "A rake.")
	links := s.mustCreate(t, "alice", "notes/links", "See [the rake](/tools/rake).")
	bobs := s.mustCreate(t, "bob", "notes/bobs", "bob's text")
	// The first save is the move itself, the second the one page with a link.
	s.arrive(2, s.swap(t, "alice", "notes/links", 1, "notes/bobs"))

	moved, err := s.Move("alice", "tools/rake", 1, "tools/garden-rake")
	if err != nil {
		t.Fatal(err)
	}
	if len(moved.LinksFixed) != 0 || len(moved.LinksNotFixed) != 1 || moved.LinksNotFixed[0] != (NotFixed{"notes/links", NotFixedBusy}) {
		t.Errorf("fixed %v, not fixed %v", moved.LinksFixed, moved.LinksNotFixed)
	}
	s.asBobLeftIt(t, "notes/links", bobs.Record, "bob's text")
	if got, err := s.read("elsewhere/notes-links"); err != nil || got.ID != links.ID || got.Revision != 1 {
		t.Errorf("the page with the link: %+v %v", got.Page, err)
	}
}

// And for the person's undo: each step is carried out on the page the plan
// was made for, or not at all, and the step says why it was not done.
func TestAnUndoStepIsForThePageInThePlan(t *testing.T) {
	type setup struct {
		s     *Service
		since time.Time
	}
	start := func(t *testing.T) setup {
		s := newService(t)
		s.joinAll(t, "alice", "bob")
		s.mustCreate(t, "alice", "notes/p", "one")
		time.Sleep(time.Millisecond)
		return setup{s, time.Now()}
	}
	// What alice does after "since", the plan it gives, the path and revision
	// the first step of the undo works on, and where bob's page ends up.
	for name, c := range map[string]struct {
		alice    func(s *Service) error
		plan     string
		at       string
		revision int
	}{
		"putting back an earlier version": {
			alice: func(s *Service) error {
				_, err := s.Update("alice", "notes/p", 1, store.Change{Content: str("two")})
				return err
			},
			plan: "notes/p:revert 1", at: "notes/p", revision: 2,
		},
		"moving it back": {
			alice: func(s *Service) error {
				_, err := s.Move("alice", "notes/p", 1, "notes/moved")
				return err
			},
			plan: "notes/moved:move notes/p", at: "notes/moved", revision: 1,
		},
		"moving it to the trash": {
			alice: func(s *Service) error {
				_, err := s.Create("alice", NewPage{Path: "notes/new", Title: "T", Content: "new"})
				return err
			},
			plan: "notes/new:trash", at: "notes/new", revision: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := start(t)
			s := in.s
			if err := c.alice(s); err != nil {
				t.Fatal(err)
			}
			bobs := s.mustCreate(t, "bob", "notes/bobs", "bob's text")
			content := "bob's text"
			if c.revision == 2 { // bob's page has to be at the same revision
				content = "bob's second text"
				r, err := s.Update("bob", "notes/bobs", 1, store.Change{Content: &content})
				if err != nil {
					t.Fatal(err)
				}
				bobs = r
			}
			if steps, err := PlanUndo(s.store.Access, "alice", in.since); err != nil || plan(steps) != c.plan {
				t.Fatalf("plan: %s %v, want %s", plan(steps), err, c.plan)
			}
			s.arrive(1, s.swap(t, "alice", c.at, c.revision, "notes/bobs"))

			steps, err := s.Undo("alice", in.since)
			if err != nil || len(steps) != 1 {
				t.Fatal(steps, err)
			}
			if steps[0].Done || steps[0].Err == nil {
				t.Errorf("the step: %+v", steps[0])
			}
			want(t, steps[0].Err, store.ErrOtherPage)
			s.asBobLeftIt(t, c.at, bobs.Record, content)
		})
	}
}

// An agent may send the page's ID with a change. The change is then refused
// when the page at that path is another one, whatever its revision, and the
// refusal says where the page meant is now, if it is in use.
func TestAChangeMayNameThePageByItsID(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	first := s.mustCreate(t, "alice", "notes/p", "first")
	if _, err := s.Move("alice", "notes/p", 1, "notes/first"); err != nil {
		t.Fatal(err)
	}
	second := s.mustCreate(t, "alice", "notes/p", "second")
	trashed := s.mustCreate(t, "alice", "notes/gone", "gone")
	if _, err := s.Delete("alice", "notes/gone", 1); err != nil {
		t.Fatal(err)
	}

	// The three changes, each naming a page that is not the one at notes/p.
	for name, id := range map[string]string{"a page now elsewhere": first.ID, "a page in the trash": trashed.ID, "no page at all": "nonsense"} {
		_, updateErr := s.Update("alice", "notes/p", 1, store.Change{Content: str("x"), PageID: id})
		_, deleteErr := s.Delete("alice", "notes/p", 1, id)
		_, moveErr := s.Move("alice", "notes/p", 1, "notes/q", id)
		for action, err := range map[string]error{"update": updateErr, "delete": deleteErr, "move": moveErr} {
			want(t, err, store.ErrOtherPage)
			if code := ErrorCode(err); code != "revision_conflict" {
				t.Errorf("%s, %s: code %q: %v", name, action, code, err)
			}
			if hint := strings.Contains(fmt.Sprint(err), "the page with that id is now at notes/first"); hint != (id == first.ID) {
				t.Errorf("%s, %s: %v", name, action, err)
			}
		}
	}
	s.unchanged(t, "notes/p", 1, "second")
	if got := s.lastLog(t); !strings.HasPrefix(got, "alice refused move notes/p revision_conflict: ") {
		t.Errorf("log: %s", got)
	}

	// Naming the page that is there, or none, works as it always did.
	if _, err := s.Update("alice", "notes/p", 1, store.Change{Content: str("second, changed"), PageID: second.ID}); err != nil {
		t.Error(err)
	}
	if _, err := s.Update("alice", "notes/p", 2, store.Change{Content: str("second, changed again")}); err != nil {
		t.Error(err)
	}
	if _, err := s.Move("alice", "notes/p", 3, "notes/q", second.ID); err != nil {
		t.Error(err)
	}
	if _, err := s.Delete("alice", "notes/q", 3, second.ID); err != nil {
		t.Error(err)
	}
	// A page that only moved is still found by the hint the old path gives.
	_, err := s.Update("alice", "notes/q", 3, store.Change{Content: str("x"), PageID: second.ID})
	want(t, err, store.ErrNotFound)
}

// The same with nothing arranged: requests about one path, sent at once, many
// times over. Whatever order they run in, each change is saved on the page its
// rules were checked on, so bob's page keeps his text and stays his.
//
// By default it tries 30 times, which takes a fraction of a second.
// FIPNI_TEST_TRIES sets how many: before a release it is run with 1000 under
// the race detector
// (CGO_ENABLED=1 FIPNI_TEST_TRIES=1000 go test -race -run RequestsAtOnce ./internal/core/).
func TestRequestsAtOnceAreEachForTheirOwnPage(t *testing.T) {
	tries := 30
	if given := os.Getenv("FIPNI_TEST_TRIES"); given != "" {
		n, err := strconv.Atoi(given)
		if err != nil || n < 1 {
			t.Fatalf("FIPNI_TEST_TRIES=%q", given)
		}
		tries = n
	}
	s := newService(t, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice", "bob")
	arrived := 0
	for i := range tries {
		at := fmt.Sprintf("notes/p%d", i)
		s.mustCreate(t, "alice", at, "alice's text")
		bobs := s.mustCreate(t, "bob", fmt.Sprintf("bobs/p%d", i), "bob's text")
		if _, err := s.Delete("bob", bobs.Path, 1); err != nil {
			t.Fatal(err)
		}
		var together sync.WaitGroup
		for _, request := range []func(){
			func() {
				s.Update("alice", at, 1, store.Change{Content: str("alice's new text"), Owner: str("alice")})
			},
			func() { s.Move("alice", at, 1, fmt.Sprintf("away/p%d", i)) },
			func() {
				// bob keeps asking while a page is still at the path.
				for range 200 {
					if _, err := s.Restore("bob", bobs.ID, at); !errors.Is(err, store.ErrExists) {
						return
					}
				}
			},
		} {
			together.Add(1)
			go func() {
				defer together.Done()
				request()
			}()
		}
		together.Wait()

		now, err := s.store.PageRecord(bobs.ID)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := s.store.Revision(bobs.ID, now.Revision)
		if err != nil {
			t.Fatal(err)
		}
		if now.Revision != 1 || now.Owner != "bob" || now.UpdatedBy != "bob" || saved.Content != "bob's text" {
			t.Fatalf("try %d: bob's page is now %+v with the text %q", i+1, now, saved.Content)
		}
		if !now.Deleted() && now.Path == at {
			arrived++
		}
	}
	t.Logf("%d tries; bob's page arrived at the path in %d of them", tries, arrived)
}
