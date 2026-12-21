package core

import (
	"slices"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// Undo is for a person only: no REST address or MCP tool reaches it. It puts
// back the pages one agent changed from a moment on, as they were before its
// first change. Nothing is erased: each step is a new revision, or a move into
// or out of the trash, made by "person", so the history keeps everything and
// an undo can itself be put right by hand.

// Why a page is left alone.
const (
	SkipOthers    = "others"     // another agent or a person changed it after this agent
	SkipChanged   = "changed"    // it is not as the agent left it
	SkipPathTaken = "path_taken" // another page now uses its path, so it cannot come back
	SkipNothing   = "nothing"    // it is already as it was
)

// UndoStep is what undoing does to one page. The parts run in this order:
// bring it back from the trash, put back an earlier revision, move it back to
// its old path, move it to the trash.
type UndoStep struct {
	PageID   string   `json:"page_id"`
	Path     string   `json:"path"`
	Restore  bool     `json:"restore,omitempty"`
	RevertTo int      `json:"revert_to,omitempty"` // 0: none
	MoveTo   string   `json:"move_to,omitempty"`   // "": stays where it is
	Trash    bool     `json:"trash,omitempty"`
	Expect   int      `json:"expect"` // the revision the page must still be at
	Skip     string   `json:"skip,omitempty"`
	Others   []string `json:"others,omitempty"` // for SkipOthers: who
	Done     bool     `json:"done,omitempty"`
	Error    string   `json:"error,omitempty"`
	// Err is the same failure, for showing it in a person's language.
	Err error `json:"-"`
}

// PlanUndo works out what undoing an agent's page changes from `since` on
// would do. It changes nothing and reads only the database, so it works while
// the server runs.
func PlanUndo(a *store.Access, agent string, since time.Time) ([]UndoStep, error) {
	entries, err := a.ChangesSince(agent, since)
	if err != nil {
		return nil, err
	}
	var order []string
	byPage := map[string][]store.Entry{}
	for _, e := range entries {
		if _, seen := byPage[e.PageID]; !seen {
			order = append(order, e.PageID)
		}
		byPage[e.PageID] = append(byPage[e.PageID], e)
	}

	steps := []UndoStep{}
	for _, id := range order {
		mine := byPage[id]
		first, last := mine[0], mine[len(mine)-1]
		page, err := a.PageRecord(id)
		if err != nil {
			return nil, err
		}
		step := UndoStep{PageID: id, Path: page.Path, Expect: page.Revision}

		// Never undo over someone else's work.
		later, err := a.PageChangesAfter(id, first.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range later {
			if e.Agent != agent && !slices.Contains(step.Others, e.Agent) {
				step.Others = append(step.Others, e.Agent)
			}
		}
		slices.Sort(step.Others)
		leftLive := last.Action != "delete"
		switch {
		case len(step.Others) > 0:
			step.Skip = SkipOthers
		case page.Revision != last.Revision || page.Deleted() == leftLive:
			step.Skip = SkipChanged
		}
		if step.Skip != "" {
			steps = append(steps, step)
			continue
		}

		// How it was before the agent's first change.
		switch first.Action {
		case "create": // it did not exist
			step.Trash = !page.Deleted()
		case "update", store.ActionFixLinks: // in use, at the revision before
			step.Restore = page.Deleted()
			step.RevertTo = first.Revision - 1
		case "delete": // in use, at the revision it had
			step.Restore = page.Deleted()
			if page.Revision != first.Revision {
				step.RevertTo = first.Revision
			}
		case "restore_page": // in the trash, at the revision it had
			if !page.Deleted() {
				if page.Revision != first.Revision {
					step.RevertTo = first.Revision
				}
				step.Trash = true
			}
		case "move": // in use, at the revision it had, at its old path
			step.Restore = page.Deleted()
			if page.Revision != first.Revision {
				step.RevertTo = first.Revision
			}
		}
		// Where it was before the agent's first change. A page that ends in
		// the trash keeps the path it has.
		before := first.Path
		if first.Action == "move" {
			before = store.MovedFrom(first)
		}
		if !step.Trash && first.Action != "create" && before != "" && before != page.Path {
			step.MoveTo = before
		}
		for _, at := range []string{page.Path, step.MoveTo} {
			if at == "" || (at == page.Path && !step.Restore) {
				continue
			}
			taken, err := a.LivePageAt(at)
			if err != nil {
				return nil, err
			}
			if taken {
				// Left alone: nothing of the plan for it stays.
				step.Skip, step.Restore, step.RevertTo, step.MoveTo, step.Trash = SkipPathTaken, false, 0, "", false
				break
			}
		}
		if step.Skip == "" && !step.Restore && step.RevertTo == 0 && step.MoveTo == "" && !step.Trash {
			step.Skip = SkipNothing
		}
		steps = append(steps, step)
	}
	return steps, nil
}

// Undo works the plan out again, on the data as it is now, and carries it
// out. A page that changes between the plan and its step is left alone, with
// the reason in its Error.
func (s *Service) Undo(agent string, since time.Time) ([]UndoStep, error) {
	steps, err := PlanUndo(s.store.Access, agent, since)
	if err != nil {
		return nil, err
	}
	note := "undo of " + agent
	for i := range steps {
		if steps[i].Skip != "" {
			continue
		}
		if err := s.undoOne(&steps[i], note); err != nil {
			steps[i].Error, steps[i].Err = err.Error(), err
		} else {
			steps[i].Done = true
		}
	}
	return steps, nil
}

func (s *Service) undoOne(step *UndoStep, note string) error {
	// Each step names the page the plan was made for: if another page has its
	// path by now, the step fails and that page is left alone.
	by := store.Author{Name: store.Person, Note: note, PageID: step.PageID}
	path, revision := step.Path, step.Expect
	if step.Restore {
		trashed, err := s.store.Trashed(step.PageID)
		if err != nil {
			return err
		}
		if trashed.Revision != revision {
			return store.ErrRevision
		}
		r, err := s.store.Restore(step.PageID, "", by)
		if err != nil {
			return err
		}
		path = r.Path
	}
	if step.RevertTo > 0 {
		old, err := s.store.Revision(step.PageID, step.RevertTo)
		if err != nil {
			return err
		}
		owner, backup := old.Owner, old.BackupOwner
		s.saving()
		p, err := s.store.Update(path, revision, store.Change{Title: &old.Title, Content: &old.Content, Tags: &old.Tags,
			Sources: &old.Sources, Owner: &owner, BackupOwner: &backup, By: store.Person, Note: note, PageID: step.PageID})
		if err != nil {
			return err
		}
		revision = p.Revision
	}
	if step.MoveTo != "" {
		s.saving()
		r, err := s.store.Move(path, revision, step.MoveTo, by)
		if err != nil {
			return err
		}
		path = r.Path
	}
	if step.Trash {
		s.saving()
		if _, err := s.store.Delete(path, revision, by); err != nil {
			return err
		}
	}
	return nil
}
