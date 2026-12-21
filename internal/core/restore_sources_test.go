package core

import (
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// A page in the trash whose sources look like they hold a secret does not come
// back, as one whose text does: not for its owner, not for an agent that would
// have to wait for approval (nothing is asked), and not through a request that
// was approved. Once the secret is redacted, it does. Such a page is from
// before the scanner knew that shape. Made-up values.
func TestAPageWithASecretInItsSourcesStaysInTheTrash(t *testing.T) {
	value := fake("AK", "IA", "QRSTUVWXYZ123456")
	for name, src := range map[string]store.Source{
		"a quote":                     {From: "the manual", Quote: "the key is " + value},
		"a quote, once in one line":   {From: "the manual", Quote: "the pass" + "word:\n" + value[:4] + "-7up-" + value[4:]},
		"where the source comes from": {From: "the manual, key " + value},
	} {
		t.Run(name, func(t *testing.T) {
			s := newService(t)
			s.joinAll(t, "alice", "bob")
			if _, err := s.store.Create("old", "T", "x", nil, store.Author{Name: "alice"}); err != nil {
				t.Fatal(err)
			}
			list := []store.Source{{From: "a book", Quote: "plain words"}, src}
			page, err := s.store.Update("old", 1, store.Change{Sources: &list, By: "alice"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.store.Delete("old", 2, store.Author{Name: "alice"}); err != nil {
				t.Fatal(err)
			}
			refused := func(err error) {
				t.Helper()
				checkRefusal(t, err, value)
				if _, err := s.store.Trashed(page.ID); err != nil {
					t.Fatalf("the page left the trash: %v", err)
				}
			}
			_, err = s.Restore("alice", page.ID, "")
			refused(err)
			_, err = s.Restore("bob", page.ID, "")
			refused(err)
			if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
				t.Errorf("a request was made: %+v", open)
			}
			// Asked for and approved before the scanner knew that shape.
			request, err := s.store.RequestApproval(store.Approval{Agent: "bob", Action: "restore_page", PageID: page.ID, Path: "old",
				Revision: 2, Change: `{}`, Reason: ReasonNotOwner}, time.Hour, MaxWaiting)
			if err != nil {
				t.Fatal(err)
			}
			s.decide(t, request.ID, true)
			_, err = s.ApplyApproval("bob", request.ID)
			refused(err)

			if _, _, err := Redact(s.store, page.ID, 0, nil, nil); err != nil {
				t.Fatal(err)
			}
			if back, err := s.Restore("alice", page.ID, ""); err != nil || back.Path != "old" || len(back.Sources) != 2 || back.Sources[0] != list[0] {
				t.Errorf("after the redaction: %+v %v", back.Page, err)
			}
		})
	}
}
