package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// fakeTokenTag builds a token-shaped tag while the test runs, so no file
// holds one.
func fakeTokenTag() string { return "gh" + "p_" + strings.Repeat("a1", 18) }

// Every tag a save sends is checked, those the page already has included,
// each as it was sent; a change that sends no tags leaves them alone.
func TestTagsAreScanned(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	token := fakeTokenTag()

	// A new page.
	_, err := s.Create("alice", NewPage{Path: "new", Title: "T", Tags: []string{"garden", token}})
	if !errors.Is(err, ErrSecretLike) || !strings.Contains(err.Error(), "in the tags, line 2") || strings.Contains(err.Error(), "a1a1") {
		t.Errorf("a new page: %v", err)
	}
	if _, err := s.read("new"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a refused page was made: %v", err)
	}
	// Checked as sent: capitals make a shape that small letters would hide.
	_, err = s.Create("alice", NewPage{Path: "new", Title: "T", Tags: []string{"AKIA" + strings.Repeat("Z7", 8)}})
	want(t, err, ErrSecretLike)
	if _, err := s.Create("alice", NewPage{Path: "new", Title: "T", Tags: []string{"garden", "2026", "to-do.later"}}); err != nil {
		t.Errorf("ordinary tags: %v", err)
	}

	// A page that has such a tag from before the check.
	if _, err := s.store.Create("old", "T", "text", []string{"garden", token}, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	again := []string{"garden", token, "more"}
	_, err = s.Update("alice", "old", 1, store.Change{Tags: &again})
	want(t, err, ErrSecretLike)
	text := "new text"
	if _, err := s.Update("alice", "old", 1, store.Change{Content: &text}); err != nil {
		t.Errorf("a change that sends no tags: %v", err)
	}
	without := []string{"garden"}
	r, err := s.Update("alice", "old", 2, store.Change{Tags: &without})
	if err != nil || !slices.Equal(r.Tags, []string{"garden"}) {
		t.Errorf("tags sent without it: %v %v", r.Tags, err)
	}
}
