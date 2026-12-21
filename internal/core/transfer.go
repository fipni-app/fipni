package core

import (
	"errors"
	"strings"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// Giving one agent's pages to another is for a person only: no REST address or
// MCP tool reaches it. An agent can already change the owners of a page it
// owns, one page at a time; this is for all the pages of an agent that is gone
// or has handed over its work. Each page gets a new version by "person" in
// which only the owners differ.

// Errors about a transfer.
var (
	ErrTransferSame = i18n.Err("err_transfer_same")
	ErrTransferTo   = i18n.Err("err_transfer_to")
	ErrNoFolder     = i18n.Err("err_transfer_folder")
)

// TransferStep is what a transfer does to one page.
type TransferStep struct {
	PageID string `json:"page_id"`
	Path   string `json:"path"`
	Expect int    `json:"expect"` // the revision the page must still be at
	// ClearBackup is true when the new owner is the page's backup owner now: an
	// agent cannot be both, so the page is left without a backup owner.
	ClearBackup bool   `json:"clear_backup,omitempty"`
	Done        bool   `json:"done,omitempty"`
	Error       string `json:"error,omitempty"`
	// Err is the same failure, for showing it in a person's language.
	Err error `json:"-"`
}

// Transfer is what a transfer does, or did.
type Transfer struct {
	Steps []TransferStep `json:"steps"`
	// BackupOnly counts the pages where the old owner is only the backup owner.
	// They are left as they are.
	BackupOnly int `json:"backup_only"`
}

// PlanTransfer works out which pages in use a transfer would change: those
// `from` owns, all of them or, when folder is not "", those in that folder and
// its subfolders. `from` may be revoked; `to` must be an agent with a key that
// works, or nobody could look after the pages. It changes nothing and reads
// only the database, so it works while the server runs.
func PlanTransfer(a *store.Access, from, to, folder string) (Transfer, error) {
	plan := Transfer{Steps: []TransferStep{}}
	if from == to {
		return plan, ErrTransferSame
	}
	if _, err := a.AgentRights(to); errors.Is(err, store.ErrNoSuchAgent) {
		return plan, i18n.Err("err_quoted", ErrTransferTo, to)
	} else if err != nil {
		return plan, err
	}
	prefix := ""
	if folder != "" {
		if err := store.ValidPath(folder); err != nil {
			return plan, err
		}
		prefix = folder + "/" // "wiki" is not the folder "wiki-old"
	}
	pages, err := a.PagesInUse()
	if err != nil {
		return plan, err
	}
	found := folder == ""
	for _, p := range pages {
		if !strings.HasPrefix(p.Path, prefix) {
			continue
		}
		found = true
		switch from {
		case p.Owner:
			plan.Steps = append(plan.Steps, TransferStep{PageID: p.ID, Path: p.Path, Expect: p.Revision, ClearBackup: p.BackupOwner == to})
		case p.BackupOwner:
			plan.BackupOnly++
		}
	}
	if !found {
		// Most likely a mistyped name: "nothing to change" would hide that.
		return plan, i18n.Err("err_quoted", ErrNoFolder, folder)
	}
	return plan, nil
}

// TransferOwner works the plan out again, on the data as it is now, and
// carries it out. A page that cannot be saved is left alone, with the reason in
// its Error, and the others go on; transferring again does the rest.
func (s *Service) TransferOwner(from, to, folder string) (Transfer, error) {
	plan, err := PlanTransfer(s.store.Access, from, to, folder)
	if err != nil {
		return plan, err
	}
	for i := range plan.Steps {
		step := &plan.Steps[i]
		change := store.Change{Owner: &to, By: store.Person, Note: "owner " + from + " to " + to, TransferOwner: true, PageID: step.PageID}
		if step.ClearBackup {
			none := ""
			change.BackupOwner = &none
		}
		s.saving()
		if _, err := s.store.Update(step.Path, step.Expect, change); err != nil {
			step.Error, step.Err = err.Error(), err
		} else {
			step.Done = true
		}
	}
	return plan, nil
}
