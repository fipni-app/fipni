// Package core holds Fipni's rules. REST and MCP both go through it, so neither
// can be a weaker way in than the other.
package core

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// MaxContentBytes is the largest page text Fipni accepts.
const MaxContentBytes = 1 << 20

const maxTitleRunes = 200

// ErrInvalid means a request broke a rule.
var ErrInvalid = i18n.Err("err_invalid")

// Service is the one door to the pages.
type Service struct {
	store *store.Store
	// live are the person's choices from config.json, already checked. They
	// are replaced whole, by UseSettings, never changed in place: a rule that
	// looks twice asks settings once and keeps what it got.
	live atomic.Pointer[liveSettings]
	// unlock is how to read the key that unlocks secrets.
	unlock unlockKey
	// ai is the optional AI helper's client (M11); it holds nil when the
	// helper is off. The person can turn it on and off while Fipni runs.
	ai atomic.Pointer[ai.Client]
	// aiStatus reports what the helper's background worker did.
	aiStatus atomic.Pointer[func() ai.Status]
	// tidyRunning is the tidy-up check under way, if any (M12): one runs at
	// a time. tidyMu guards it.
	tidyMu      sync.Mutex
	tidyRunning *tidyRun
	// beforeSave is set only by tests. It runs between the rules being
	// checked and the change being saved, the moment at which another
	// request can come in.
	beforeSave func()
}

// saving marks the moment between the rules being checked and the change
// being handed to the store. It does nothing unless a test set beforeSave.
func (s *Service) saving() {
	if s.beforeSave != nil {
		s.beforeSave()
	}
}

// given returns the one optional value a caller passed, or "".
func given(optional []string) string {
	if len(optional) == 0 {
		return ""
	}
	return optional[0]
}

// New returns a Service that follows the given settings.
func New(s *store.Store, settings config.Config) *Service {
	service := &Service{store: s}
	service.live.Store(&liveSettings{settings, settings.Proxies()})
	return service
}

// liveSettings are the settings in use, with the reverse proxies read from
// them once: the web page asks for those at every request.
type liveSettings struct {
	config.Config
	proxies []netip.Prefix
}

// UseSettings makes Fipni follow these settings from now on. They must have been
// checked (config.Parse). Only what starts Fipni and the person's Settings page
// call it (internal/settings): no agent's request leads here.
func (s *Service) UseSettings(settings config.Config) {
	s.live.Store(&liveSettings{settings, settings.Proxies()})
}

// Settings are the settings in use now.
func (s *Service) Settings() config.Config { return s.live.Load().Config }

// Warning tells the caller about something that is allowed but worth knowing.
type Warning struct {
	Code  string // there is a message called "warning_<code>"
	Value int
	// Path is, for WarningRedirectReplaced, where the old page is now. The
	// warnings about a mark say what they keep here.
	Path string
}

const (
	WarningDepth          = "depth"
	WarningChangedOutside = "changed_outside"
	WarningQuoteLost      = "quote_lost" // a source came again without the quote it had
)

// Message is the warning in words.
func (w Warning) Message(text i18n.Printer) string {
	switch w.Code {
	case WarningDepth, WarningLinked, WarningMarkDay, WarningMarkLink, WarningMarkPlace, WarningMarkMore, WarningQuoteLost:
		return text.T("warning_"+w.Code, w.Value)
	case WarningRedirectReplaced:
		return text.T("warning_"+w.Code, w.Path)
	case WarningMarkFuture, WarningMarkNoPage, WarningQuoteNotThere, WarningQuoteTrash, WarningQuoteNoPage:
		return text.T("warning_"+w.Code, w.Value, w.Path)
	}
	return text.T("warning_" + w.Code)
}

// Result is a page and any warnings about it.
type Result struct {
	store.Page
	Warnings []Warning
	// MovedFrom is the old path a read asked for, when it reached the page
	// through a redirect.
	MovedFrom string
	// Replaced is set when the page was read and the whole of it no longer
	// holds.
	Replaced *Replaced
	// After a move: the pages whose links Fipni changed to the new path, and
	// those it left as they were, with why. Their links still reach the page
	// through its old path.
	LinksFixed    []string
	LinksNotFixed []NotFixed
}

// Depth is the number of folders above a page.
func Depth(pagePath string) int { return strings.Count(pagePath, "/") }

func (s *Service) result(p store.Page) Result {
	r := Result{Page: p}
	if d := Depth(p.Path); d >= s.Settings().DepthWarning {
		r.Warnings = append(r.Warnings, Warning{Code: WarningDepth, Value: d})
	}
	if p.ChangedOutside {
		r.Warnings = append(r.Warnings, Warning{Code: WarningChangedOutside})
	}
	return r
}

func invalid(key string, args ...any) error {
	return i18n.Err("err_pair", ErrInvalid, i18n.Err(key, args...))
}

func checkTitle(title string) error {
	if strings.TrimSpace(title) == "" {
		return invalid("err_title_empty")
	}
	if !utf8.ValidString(title) || utf8.RuneCountInString(title) > maxTitleRunes {
		return invalid("err_title_text")
	}
	if strings.ContainsFunc(title, func(r rune) bool { return unicode.IsControl(r) || r == ' ' || r == ' ' }) {
		return invalid("err_title_line")
	}
	return nil
}

func checkContent(content string) error {
	if len(content) > MaxContentBytes {
		return invalid("err_content_size")
	}
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return invalid("err_content_text")
	}
	return nil
}

// NewPage is what an agent sends to make a page. The agent becomes its owner.
type NewPage struct {
	Path, Title, Content string
	Tags                 []string
	BackupOwner          string         // optional
	Sources              []store.Source // optional
}

// Create makes a new page. Every method that changes something takes `who`, the
// agent asking, which the front door has already identified.
func (s *Service) Create(who string, n NewPage) (Result, error) {
	r, err := s.create(who, n, 0)
	if err != nil {
		return r, s.refused(who, "create", n.Path, err)
	}
	return r, nil
}

// create makes a page. approval is the approved request it carries out, or 0
// for a change that is checked for whether it needs one.
func (s *Service) create(who string, n NewPage, approval int64) (Result, error) {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return Result{}, err
	}
	if err := errors.Join(checkTitle(n.Title), checkContent(n.Content)); err != nil {
		return Result{}, err
	}
	if err := store.ValidPath(n.Path); err != nil {
		return Result{}, err
	}
	if _, err := store.NormalizeTags(n.Tags); err != nil {
		return Result{}, err
	}
	if err := checkSources(n.Sources); err != nil {
		return Result{}, err
	}
	if n.BackupOwner != "" {
		if n.BackupOwner == who {
			return Result{}, invalid("err_backup_owner_same")
		}
		if err := s.mustBeAgent(n.BackupOwner); err != nil {
			return Result{}, err
		}
	}
	if err := errors.Join(scanPath(n.Path), scan(&n.Title, &n.Content), scanSources(n.Sources), scanTags(n.Tags)); err != nil {
		return Result{}, err
	}
	n.Sources = quotesInOneLine(n.Sources)
	if approval == 0 {
		reason, err := s.approvalReason(who, "create", nil)
		if err != nil {
			return Result{}, err
		}
		if reason != "" {
			what := Requested{Title: &n.Title, Content: &n.Content, Tags: &n.Tags}
			if len(n.Sources) > 0 {
				what.Sources = &n.Sources
			}
			if n.BackupOwner != "" {
				what.BackupOwner = &n.BackupOwner
			}
			return Result{}, s.ask(who, "create", store.Record{Path: n.Path}, what, reason)
		}
	}
	if err := s.brake(who); err != nil {
		return Result{}, err
	}
	replaced := s.redirectAt(n.Path, "")
	p, err := s.store.Create(n.Path, n.Title, n.Content, n.Tags,
		store.Author{Name: who, BackupOwner: n.BackupOwner, Sources: n.Sources, Approval: approval})
	if err != nil {
		return Result{}, err
	}
	r := s.saved(p)
	r.Warnings = append(r.Warnings, s.quoteWarnings(p.Sources)...)
	return s.withReplaced(r, replaced), nil
}

// known guards against a caller that was never identified.
func known(who string) error {
	if !store.ValidAgentName(who) {
		return i18n.Err("err_caller_unknown", ErrForbidden)
	}
	return nil
}

// Read returns the current version of a page.
func (s *Service) Read(who, pagePath string) (Result, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return Result{}, err
	}
	return s.read(pagePath)
}

// read returns the page at a path or, if none is there, the page an old path
// leads to.
func (s *Service) read(pagePath string) (Result, error) {
	p, err := s.store.Get(pagePath)
	if errors.Is(err, store.ErrNotFound) {
		target, rerr := s.store.Redirect(pagePath)
		if rerr != nil || target.Deleted() {
			return Result{}, s.movedHint(pagePath, err)
		}
		p, err = s.store.Get(target.Path)
		if err == nil {
			r := s.shown(p)
			r.MovedFrom = pagePath
			return r, nil
		}
	}
	if err != nil {
		return Result{}, err
	}
	return s.shown(p), nil
}

// Update saves a new version. base is the revision the caller read; if the page
// has changed since, nothing is saved. Nil fields of change stay as they were.
// change.PageID is optional: the page's ID as the caller read it. With it,
// nothing is saved either when another page is at that path now.
func (s *Service) Update(who, pagePath string, base int, change store.Change) (Result, error) {
	r, err := s.update(who, pagePath, base, change, 0)
	if err != nil {
		return r, s.refused(who, "update", pagePath, err)
	}
	return r, nil
}

func (s *Service) update(who, pagePath string, base int, change store.Change, approval int64) (Result, error) {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return Result{}, err
	}
	if base < 1 {
		return Result{}, invalid("err_base_revision")
	}
	if change.Title == nil && change.Content == nil && change.Tags == nil && change.Sources == nil && change.Owner == nil &&
		change.BackupOwner == nil {
		return Result{}, invalid("err_nothing_to_change")
	}
	if change.Title != nil {
		if err := checkTitle(*change.Title); err != nil {
			return Result{}, err
		}
	}
	if change.Content != nil {
		if err := checkContent(*change.Content); err != nil {
			return Result{}, err
		}
	}
	if change.Tags != nil {
		if _, err := store.NormalizeTags(*change.Tags); err != nil {
			return Result{}, err
		}
	}
	if change.Sources != nil {
		if err := checkSources(*change.Sources); err != nil {
			return Result{}, err
		}
	}
	if err := scan(change.Title, change.Content); err != nil {
		return Result{}, err
	}
	if change.Sources != nil {
		if err := scanSources(*change.Sources); err != nil {
			return Result{}, err
		}
		list := quotesInOneLine(*change.Sources)
		change.Sources = &list
	}
	if change.Tags != nil {
		if err := scanTags(*change.Tags); err != nil {
			return Result{}, err
		}
	}
	page, err := s.current(pagePath, base, change.PageID)
	if err != nil {
		return Result{}, err
	}
	if change.Owner != nil || change.BackupOwner != nil {
		if err := s.checkOwners(who, page, change); err != nil {
			return Result{}, err
		}
	}
	if approval == 0 {
		reason, err := s.approvalReason(who, "update", &page.Record)
		if err != nil {
			return Result{}, err
		}
		if reason == ReasonNotOwner {
			folder, err := s.sharedWith(who, page.Path)
			if err != nil {
				return Result{}, err
			}
			if folder != "" {
				// The log and the page's history say why it did not wait.
				reason, change.Note = "", "shared folder "+folder
			}
		}
		if reason != "" {
			return Result{}, s.ask(who, "update", page.Record, Requested{Title: change.Title, Content: change.Content,
				Tags: change.Tags, Sources: change.Sources, Owner: change.Owner, BackupOwner: change.BackupOwner}, reason)
		}
	}
	if err := s.brake(who); err != nil {
		return Result{}, err
	}
	// The store is told which page the rules above were checked on. It looks
	// again under its lock, and saves on that page or not at all.
	change.By, change.Approval, change.PageID = who, approval, page.ID
	s.saving()
	p, err := s.store.Update(pagePath, base, change)
	if err != nil {
		return Result{}, err
	}
	r := s.saved(p)
	r.Warnings = append(r.Warnings, quotesLost(page.Sources, p.Sources)...)
	if change.Sources != nil { // whoever sent none is not told of quotes it did not touch
		r.Warnings = append(r.Warnings, s.quoteWarnings(p.Sources)...)
	}
	return r, nil
}

// current returns a page as it is now, if it is still at the revision the
// caller read and its file is as Fipni saved it. The store checks again when it
// makes the change; checking here first means no approval is asked for a
// change that could not happen. id is the page's ID as the caller read it, or
// "" if the caller sent none.
func (s *Service) current(pagePath string, base int, id string) (store.Page, error) {
	page, err := s.store.Get(pagePath)
	if err != nil {
		return page, s.movedHint(pagePath, err)
	}
	if id != "" && page.ID != id {
		return page, s.otherPage(id)
	}
	if page.Revision != base {
		return page, i18n.Err("err_now_at_revision", store.ErrRevision, page.Revision)
	}
	if page.ChangedOutside {
		return page, i18n.Err("err_pair", store.ErrOutsideChange, page.Path)
	}
	return page, nil
}

// otherPage is the refusal for a change that names, by its ID, a page that is
// not the one at the path. If the page it names is in use somewhere else, the
// refusal says where.
func (s *Service) otherPage(id string) error {
	if r, err := s.store.PageRecord(id); err == nil && !r.Deleted() {
		return i18n.Err("err_page_now_at", store.ErrOtherPage, r.Path)
	}
	return store.ErrOtherPage
}

// Delete moves a page to the trash. There is no permanent delete in this
// version. The result has the page's record, without its text, and a warning
// if other pages link to it. id is optional: the page's ID as the caller read
// it. With it, nothing is trashed when another page is at that path now.
func (s *Service) Delete(who, pagePath string, base int, id ...string) (Result, error) {
	r, err := s.delete(who, pagePath, given(id), base, 0)
	if err != nil {
		return r, s.refused(who, "delete", pagePath, err)
	}
	return r, nil
}

func (s *Service) delete(who, pagePath, id string, base int, approval int64) (Result, error) {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return Result{}, err
	}
	if base < 1 {
		return Result{}, invalid("err_base_revision")
	}
	page, err := s.current(pagePath, base, id)
	if err != nil {
		return Result{}, err
	}
	if approval == 0 {
		reason, err := s.approvalReason(who, "delete", &page.Record)
		if err != nil {
			return Result{}, err
		}
		if reason != "" {
			return Result{}, s.ask(who, "delete", page.Record, Requested{}, reason)
		}
	}
	if err := s.brake(who); err != nil {
		return Result{}, err
	}
	s.saving()
	r, err := s.store.Delete(pagePath, base, store.Author{Name: who, Approval: approval, PageID: page.ID})
	if err != nil {
		return Result{}, err
	}
	out := Result{Page: store.Page{Record: r}}
	if n := s.linkedFrom(r); n > 0 {
		out.Warnings = append(out.Warnings, Warning{Code: WarningLinked, Value: n})
	}
	return out, nil
}

// Restore brings a page back from the trash. newPath may be empty.
func (s *Service) Restore(who, id, newPath string) (Result, error) {
	r, err := s.restore(who, id, newPath, 0)
	if err != nil {
		return Result{}, s.refused(who, "restore_page", id, err)
	}
	return r, nil
}

func (s *Service) restore(who, id, newPath string, approval int64) (Result, error) {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return Result{}, err
	}
	if newPath != "" {
		if err := store.ValidPath(newPath); err != nil {
			return Result{}, err
		}
	}
	// A page in the trash may have been written before the scanner existed.
	trashed, err := s.store.Trashed(id)
	if err != nil {
		return Result{}, err
	}
	saved, err := s.store.Revision(id, trashed.Revision)
	if err != nil {
		return Result{}, err
	}
	// Back to where it was, the path is not chosen now.
	if newPath != trashed.Path {
		if err := scanPath(newPath); err != nil {
			return Result{}, err
		}
	}
	if err := errors.Join(scan(&saved.Title, &saved.Content), scanSources(saved.Sources), scanTags(saved.Tags)); err != nil {
		return Result{}, err
	}
	if approval == 0 {
		reason, err := s.approvalReason(who, "restore_page", &trashed)
		if err != nil {
			return Result{}, err
		}
		if reason != "" {
			return Result{}, s.ask(who, "restore_page", trashed, Requested{NewPath: newPath}, reason)
		}
	}
	if err := s.brake(who); err != nil {
		return Result{}, err
	}
	r, err := s.store.Restore(id, newPath, store.Author{Name: who, Approval: approval})
	if err != nil {
		return Result{}, err
	}
	return s.read(r.Path)
}

// Listing is the contents of one folder.
type Listing struct {
	Folders []string // full paths of the folders directly inside
	Pages   []store.Record
}

// List shows a folder ("" is the top). With recursive set, it returns every
// page underneath it. Folders exist because pages are in them.
func (s *Service) List(who, folder string, recursive bool) (Listing, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return Listing{Folders: []string{}, Pages: []store.Record{}}, err
	}
	return s.list(folder, recursive)
}

func (s *Service) list(folder string, recursive bool) (Listing, error) {
	out := Listing{Folders: []string{}, Pages: []store.Record{}}
	prefix := ""
	if folder != "" {
		if err := store.ValidPath(folder); err != nil {
			return out, err
		}
		prefix = folder + "/"
	}
	all, err := s.store.List()
	if err != nil {
		return out, err
	}
	found := folder == ""
	for _, r := range all {
		rest, ok := strings.CutPrefix(r.Path, prefix)
		if !ok {
			continue
		}
		found = true
		sub, _, nested := strings.Cut(rest, "/")
		if nested {
			out.Folders = append(out.Folders, prefix+sub)
		}
		if recursive || !nested {
			out.Pages = append(out.Pages, r)
		}
	}
	if !found {
		return out, store.ErrNotFound
	}
	slices.Sort(out.Folders)
	out.Folders = slices.Compact(out.Folders)
	return out, nil
}

// Trash lists the pages in the trash.
func (s *Service) Trash(who string) ([]store.Record, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return nil, err
	}
	return s.store.Trash()
}

// History lists the saved versions of a page, oldest first: who saved each
// and when, and what the activity log says was done at it (open question 27).
func (s *Service) History(who, id string) ([]store.Version, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return nil, err
	}
	return s.history(id)
}

func (s *Service) history(id string) ([]store.Version, error) {
	versions, err := s.store.Versions(id)
	if err != nil {
		return nil, s.notAnID(id, err)
	}
	entries, err := s.store.PageLog(id)
	if err != nil {
		return nil, err
	}
	at := map[int]int{} // version number to its place in versions
	for i, v := range versions {
		at[v.Revision] = i
	}
	for _, e := range entries {
		if i, ok := at[e.Revision]; ok {
			versions[i].Changes = append(versions[i].Changes, e)
		}
	}
	return versions, nil
}

// Revision reads one saved version of a page.
func (s *Service) Revision(who, id string, n int) (store.Page, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return store.Page{}, err
	}
	p, err := s.store.Revision(id, n)
	return p, s.notAnID(id, err)
}

// notAnID explains a page history lookup that found nothing because it was
// given a page's path: history takes the ID, which stays the same through
// moves. Agents did this twice in M8 (a small model, and a test agent). Any
// other error is returned as it is.
func (s *Service) notAnID(id string, err error) error {
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if p, getErr := s.store.Get(id); getErr == nil {
		return i18n.Err("err_history_path", store.ErrNotFound, id, p.ID)
	}
	return err
}
