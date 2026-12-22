package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// Undo never overwrites a person's later work: a fipni accept or a fipni redact
// between two edits of the agent leaves the page alone, listed as changed by
// person. A fipni revert adds nothing of the person's to the page, so undo goes
// on as before (the maintainer's decision, M13). Made-up text only.
func TestUndoLeavesAlonePagesThePersonChangedInBetween(t *testing.T) {
	for _, tc := range []struct{ between, want string }{
		{"accept", "notes/router:skip others person"},
		{"redact", "notes/router:skip others person"},
		{"revert", "notes/router:revert 1"},
	} {
		t.Run(tc.between, func(t *testing.T) {
			dir := t.TempDir()
			st, err := store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			s := New(st, newService(t, approvalsOff).Settings())
			s.joinAll(t, "alice")
			if _, err := st.Create("notes/router", "Router", "first text\nsecond line", nil, store.Author{Name: "alice"}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
			since := time.Now()
			if _, err := s.Update("alice", "notes/router", 1, store.Change{Content: str("alice's first edit\nsecond line")}); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "pages", "notes", "router.md")
			handEdit := func() {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(strings.Replace(string(data), "second line", "corrected by hand", 1)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			switch tc.between {
			case "accept":
				handEdit()
				if _, _, err := st.Accept("notes/router"); err != nil {
					t.Fatal(err)
				}
			case "redact":
				if _, _, err := Redact(st, "notes/router", 2, []int{2}, nil); err != nil {
					t.Fatal(err)
				}
			case "revert":
				handEdit()
				if _, _, err := st.Revert("notes/router"); err != nil {
					t.Fatal(err)
				}
			}
			now, err := st.Get("notes/router")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Update("alice", "notes/router", now.Revision, store.Change{Content: str("alice's second edit")}); err != nil {
				t.Fatal(err)
			}
			steps, err := PlanUndo(st.Access, "alice", since)
			if err != nil {
				t.Fatal(err)
			}
			if got := plan(steps); got != tc.want {
				t.Errorf("with a fipni %s in between: plan %q, want %q", tc.between, got, tc.want)
			}
		})
	}
}
