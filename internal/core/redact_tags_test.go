package core

import (
	"bytes"
	"io/fs"
	"os"
	"slices"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// A redaction takes a tag that looks like it holds a secret off every saved
// version, whole, and leaves the others. The current version becomes a new one
// without it. Afterwards the tag is in no file of the data folder. Such a tag is
// from before the scanner looked at tags, or knew that shape. Made-up values.
func TestRedactTakesOffATagWithASecret(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	token := fakeTokenTag()
	made, err := s.store.Create("old", "T", "text", []string{"garden", token, "water"}, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	// Version 2 is an agent's, without it; version 3 has it again.
	for i, tags := range [][]string{{"garden"}, {token}} {
		if _, err := s.store.Update("old", i+1, store.Change{Tags: &tags, By: "alice"}); err != nil {
			t.Fatal(err)
		}
	}

	_, plan, err := PlanRedact(s.store, "old", 0, nil, nil)
	if err != nil || len(plan) != 2 || plan[0].Revision != 1 || plan[1].Revision != 3 || !plan[1].Current {
		t.Fatalf("the plan: %+v %v", plan, err)
	}
	if want := []Finding{{"tags", 2, "token"}}; !slices.Equal(plan[0].Findings, want) {
		t.Errorf("version 1: %+v, want %+v", plan[0].Findings, want)
	}

	r, _, err := Redact(s.store, "old", 0, nil, nil)
	if err != nil || r.Revision != 4 || r.UpdatedBy != store.Person || len(r.Tags) != 0 {
		t.Fatalf("after the redaction: %+v %v", r, err)
	}
	for n, want := range map[int][]string{1: {"garden", "water"}, 2: {"garden"}, 3: {}, 4: {}} {
		if p, err := s.Revision("alice", made.ID, n); err != nil || !slices.Equal(p.Tags, want) || p.Content != "text" {
			t.Errorf("version %d: tags %q, want %q (%v)", n, p.Tags, want, err)
		}
	}
	if p, err := s.read("old"); err != nil || len(p.Tags) != 0 || p.ChangedOutside {
		t.Errorf("the page: %+v %v", p, err)
	}
	if problems, err := s.store.Check(); err != nil || len(problems) != 0 {
		t.Errorf("problems: %v %v", problems, err)
	}
	folder := os.DirFS(s.store.Dir())
	err = fs.WalkDir(folder, ".", func(name string, d fs.DirEntry, err error) error {
		// The lock is an empty file, which Windows lets nobody read while Fipni has it.
		if err != nil || !d.Type().IsRegular() || name == "lock" {
			return err
		}
		data, err := fs.ReadFile(folder, name)
		if bytes.Contains(data, []byte(token)) {
			t.Errorf("%s still holds the tag", name)
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

// A page in the trash with such a tag stays there until it is redacted, as one
// with a secret in its text does.
func TestAPageWithASecretInItsTagsStaysInTheTrash(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	token := fakeTokenTag()
	made, err := s.store.Create("old", "T", "text", []string{"garden", token}, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("alice", "old", 1); err != nil {
		t.Fatal(err)
	}
	_, err = s.Restore("alice", made.ID, "")
	checkRefusal(t, err, token)
	if _, err := s.store.Trashed(made.ID); err != nil {
		t.Fatalf("the page left the trash: %v", err)
	}
	if _, _, err := Redact(s.store, made.ID, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	if back, err := s.Restore("alice", made.ID, ""); err != nil || !slices.Equal(back.Tags, []string{"garden"}) {
		t.Errorf("after the redaction: %+v %v", back.Page, err)
	}
}
