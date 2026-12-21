package core

import (
	"errors"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// WarningRedirectReplaced says a page now uses a path that used to lead to
// another page, so links to that path that were not changed reach this page.
const WarningRedirectReplaced = "redirect_replaced"

// WarningLinksNotLooked says that after a move Fipni could not look through the
// pages for links to change, so it changed none: that is not "none to change".
const WarningLinksNotLooked = "links_not_looked"

// Move gives a page a new path. Moving another agent's page needs approval,
// as editing it does. The old path keeps leading to the page for reading. id
// is optional: the page's ID as the caller read it. With it, nothing moves
// when another page is at that path now.
func (s *Service) Move(who, pagePath string, base int, newPath string, id ...string) (Result, error) {
	r, err := s.move(who, pagePath, given(id), base, newPath, 0)
	if err != nil {
		return r, s.refused(who, "move", pagePath, err)
	}
	return r, nil
}

func (s *Service) move(who, pagePath, id string, base int, newPath string, approval int64) (Result, error) {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return Result{}, err
	}
	if base < 1 {
		return Result{}, invalid("err_base_revision")
	}
	if err := store.ValidPath(newPath); err != nil {
		return Result{}, err
	}
	page, err := s.current(pagePath, base, id)
	if err != nil {
		return Result{}, err
	}
	if newPath == page.Path {
		return Result{}, invalid("err_already_at", newPath)
	}
	if err := scanPath(newPath); err != nil {
		return Result{}, err
	}
	// Refused before any approval is asked: a person is never asked to approve
	// a move that could not happen.
	if _, err := s.store.Get(newPath); err == nil {
		return Result{}, i18n.Err("err_pair", store.ErrExists, newPath)
	} else if !errors.Is(err, store.ErrNotFound) {
		return Result{}, err
	}
	if approval == 0 {
		reason, err := s.approvalReason(who, "move", &page.Record)
		if err != nil {
			return Result{}, err
		}
		if reason != "" {
			return Result{}, s.ask(who, "move", page.Record, Requested{NewPath: newPath}, reason)
		}
	}
	if err := s.brake(who); err != nil {
		return Result{}, err
	}
	replaced := s.redirectAt(newPath, page.ID)
	s.saving()
	r, err := s.store.Move(pagePath, base, newPath, store.Author{Name: who, Approval: approval, PageID: page.ID})
	if err != nil {
		return Result{}, err
	}
	fixed, notFixed, looked := s.fixLinks(who, r, page.Path)
	p, err := s.read(r.Path)
	if err != nil {
		return Result{}, err
	}
	p.LinksFixed, p.LinksNotFixed = fixed, notFixed
	if !looked {
		p.Warnings = append(p.Warnings, Warning{Code: WarningLinksNotLooked})
	}
	return s.withReplaced(p, replaced), nil
}

// Why a page's links were not changed after a move.
const (
	NotFixedUnsure  = "unsure"          // Fipni could not change them and be sure nothing else changed
	NotFixedSecret  = "secret_like"     // the page holds text that looks like a secret, from before the scanner
	NotFixedOutside = "changed_outside" // its file was changed outside Fipni
	NotFixedBusy    = "busy"            // it changed meanwhile, or has an unfinished change
)

// NotFixed is a page whose links to a moved page were left as they were.
type NotFixed struct {
	Path   string
	Reason string
}

// fixLinks changes every link to the moved page's old paths, in every page in
// use (the moved page included), into a link to where it is now. Only the
// addresses change, and links.Rewrite checks that. Each page gets a new
// version saved under the agent that moved the page, logged as fix_links:
// undo of that agent puts them back, and the brake does not count them. No
// approval is asked: the move was the decision (M8 plan, decision 2). A page
// that cannot be changed is left as it is and listed; the redirect keeps its
// links working. looked is false when Fipni could not look through the pages at
// all, so changed none.
func (s *Service) fixLinks(who string, moved store.Record, from string) (fixed []string, notFixed []NotFixed, looked bool) {
	fixed, notFixed = []string{}, []NotFixed{}
	old, err := s.store.RedirectsTo(moved.ID)
	if err != nil {
		return fixed, notFixed, false
	}
	pages, err := s.store.Texts()
	if err != nil {
		return fixed, notFixed, false
	}
	note := "links fixed: " + from + " moved to " + moved.Path
	for _, p := range pages {
		if !linksToAny(p.Content, old) {
			continue
		}
		content, ok := p.Content, true
		for _, oldPath := range old {
			if content, ok = links.Rewrite(content, oldPath, moved.Path); !ok {
				break
			}
		}
		if !ok {
			notFixed = append(notFixed, NotFixed{p.Path, NotFixedUnsure})
			continue
		}
		if scan(nil, &content) != nil {
			notFixed = append(notFixed, NotFixed{p.Path, NotFixedSecret})
			continue
		}
		s.saving()
		_, err := s.store.Update(p.Path, p.Revision, store.Change{Content: &content, By: who, Note: note, FixLinks: true, PageID: p.ID})
		switch {
		case err == nil:
			fixed = append(fixed, p.Path)
		case errors.Is(err, store.ErrOutsideChange):
			notFixed = append(notFixed, NotFixed{p.Path, NotFixedOutside})
		default:
			notFixed = append(notFixed, NotFixed{p.Path, NotFixedBusy})
		}
	}
	return fixed, notFixed, true
}

// redirectAt returns where the page is now that a redirect at pagePath leads
// to, if that is a page other than self. Only for a warning: a failure to
// read counts as none.
func (s *Service) redirectAt(pagePath, self string) string {
	target, err := s.store.Redirect(pagePath)
	if err != nil || target.ID == self {
		return ""
	}
	return target.Path
}

func (s *Service) withReplaced(r Result, oldPage string) Result {
	if oldPage != "" {
		r.Warnings = append(r.Warnings, Warning{Code: WarningRedirectReplaced, Path: oldPage})
	}
	return r
}

// movedHint adds where a page went to a "not found" for one of its old
// paths, so an agent that kept the old path knows what to use. Changes are
// never made through an old path: the agent must name the page where it is.
func (s *Service) movedHint(pagePath string, err error) error {
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	target, rerr := s.store.Redirect(pagePath)
	switch {
	case rerr != nil:
		return err
	case target.Deleted():
		return i18n.Err("err_moved_trash", err, target.Path)
	}
	return i18n.Err("err_moved_to", err, target.Path)
}
