// Package api is the REST interface. It only translates between HTTP and the
// core; every rule lives in internal/core.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

type server struct {
	core *core.Service
	text i18n.Printer
	log  *slog.Logger
}

type pageInfo struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	Title     string    `json:"title"`
	Tags      []string  `json:"tags"`
	Revision  int       `json:"revision"`
	Owner     string    `json:"owner"`
	Backup    string    `json:"backup_owner"`
	UpdatedBy string    `json:"updated_by"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	DeletedAt time.Time `json:"deleted_at,omitzero"`
}

type pageBody struct {
	pageInfo
	Content  string         `json:"content"`
	Sources  []store.Source `json:"sources"`
	Warnings []warning      `json:"warnings,omitempty"`
	// MovedFrom is the old path asked for, when the page has moved.
	MovedFrom string        `json:"moved_from,omitempty"`
	Replaced  *replacedBody `json:"replaced,omitempty"`
	// After a move: pages whose links Fipni changed, and pages it left.
	LinksFixed    []string   `json:"links_fixed,omitempty"`
	LinksNotFixed []notFixed `json:"links_not_fixed,omitempty"`
}

// replacedBody says that a whole page no longer holds, and where the newer
// one is (M14). Either field is empty when the page does not say it.
type replacedBody struct {
	Day       string `json:"day"`
	NewerPage string `json:"newer_page"`
}

func replacedOf(r *core.Replaced) *replacedBody {
	if r == nil {
		return nil
	}
	return &replacedBody{r.Day, r.Newer}
}

type notFixed struct {
	Path    string `json:"path"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func info(r store.Record) pageInfo {
	return pageInfo{ID: r.ID, Path: r.Path, Title: r.Title, Tags: append([]string{}, r.Tags...), Revision: r.Revision,
		Owner: r.Owner, Backup: r.BackupOwner, UpdatedBy: r.UpdatedBy, Created: r.Created, Updated: r.Updated, DeletedAt: r.DeletedAt}
}

func infos(records []store.Record) []pageInfo {
	out := []pageInfo{}
	for _, r := range records {
		out = append(out, info(r))
	}
	return out
}

func (s *server) page(r core.Result) pageBody {
	body := pageBody{pageInfo: info(r.Record), Content: r.Content, Sources: append([]store.Source{}, r.Sources...),
		MovedFrom: r.MovedFrom, Replaced: replacedOf(r.Replaced), LinksFixed: r.LinksFixed}
	for _, n := range r.LinksNotFixed {
		body.LinksNotFixed = append(body.LinksNotFixed, notFixed{n.Path, n.Reason, s.text.T("link_not_fixed_" + n.Reason)})
	}
	for _, w := range r.Warnings {
		body.Warnings = append(body.Warnings, warning{w.Code, w.Message(s.text)})
	}
	return body
}

// New returns the REST handler. It does not check who is calling: only
// internal/server may serve it, behind that check.
func New(service *core.Service, text i18n.Printer, log *slog.Logger) http.Handler {
	s := &server{service, text, log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/pages", s.list)
	mux.HandleFunc("POST /api/v1/pages", s.create)
	mux.HandleFunc("GET /api/v1/pages/{path...}", s.read)
	mux.HandleFunc("PUT /api/v1/pages/{path...}", s.update)
	mux.HandleFunc("DELETE /api/v1/pages/{path...}", s.delete)
	mux.HandleFunc("GET /api/v1/links/{path...}", s.links)
	mux.HandleFunc("GET /api/v1/tidy", s.tidy)
	mux.HandleFunc("POST /api/v1/rule-proposals", s.proposeRules)
	mux.HandleFunc("GET /api/v1/templates", s.templates)
	mux.HandleFunc("GET /api/v1/templates/{name}", s.template)
	mux.HandleFunc("POST /api/v1/move/{path...}", s.move)
	mux.HandleFunc("GET /api/v1/search", s.search)
	mux.HandleFunc("GET /api/v1/index", s.index)
	mux.HandleFunc("GET /api/v1/tags", s.tags)
	mux.HandleFunc("GET /api/v1/agents", s.agents)
	mux.HandleFunc("GET /api/v1/activity", s.activity)
	mux.HandleFunc("GET /api/v1/revisions/{id}", s.revisions)
	mux.HandleFunc("GET /api/v1/revisions/{id}/{number}", s.revision)
	mux.HandleFunc("GET /api/v1/trash", s.trash)
	mux.HandleFunc("POST /api/v1/trash/{id}/restore", s.restore)
	mux.HandleFunc("GET /api/v1/approvals/{id}", s.approval)
	mux.HandleFunc("POST /api/v1/approvals/{id}/apply", s.apply)
	mux.HandleFunc("POST /api/v1/stop", s.stop)
	mux.HandleFunc("GET /api/v1/secrets", s.secrets)
	mux.HandleFunc("POST /api/v1/secrets", s.createSecret)
	mux.HandleFunc("GET /api/v1/secrets/{name}", s.readSecret)
	mux.HandleFunc("PUT /api/v1/secrets/{name}", s.changeSecret)
	mux.HandleFunc("POST /api/v1/secrets/{name}/access", s.askSecretAccess)
	mux.HandleFunc("GET /api/v1/start", s.start)
	mux.HandleFunc("GET /api/v1/todos", s.todos)
	mux.HandleFunc("POST /api/v1/todos", s.addTodo)
	mux.HandleFunc("POST /api/v1/handoffs", s.handOff)
	mux.HandleFunc("GET /api/v1/todos/{id}", s.todo)
	mux.HandleFunc("POST /api/v1/todos/{id}/{action}", s.updateTodo)
	return mux
}

func (s *server) send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.log.Warn("could not send a reply", "error", err)
	}
}

// WriteError sends an error. code is for programs, message is for people (in
// the server's language) and detail says exactly what was wrong (English).
func WriteError(w http.ResponseWriter, text i18n.Printer, status int, code, detail string) {
	body := map[string]string{"code": code, "message": text.T("error_" + code)}
	if detail != "" {
		body["detail"] = detail
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": body}) // nothing to do if the caller has gone
}

func (s *server) problem(w http.ResponseWriter, status int, code, detail string) {
	WriteError(w, s.text, status, code, detail)
}

// statuses gives the HTTP status for each error code from the core.
var statuses = map[string]int{
	"invalid":            http.StatusBadRequest,
	"invalid_path":       http.StatusBadRequest,
	"invalid_tag":        http.StatusBadRequest,
	"not_found":          http.StatusNotFound,
	"exists":             http.StatusConflict,
	"revision_conflict":  http.StatusConflict,
	"forbidden":          http.StatusForbidden,
	"no_right":           http.StatusForbidden,
	"secret_like":        http.StatusUnprocessableEntity,
	"secrets_not_set_up": http.StatusConflict,
	"secrets_locked":     http.StatusConflict,
	"secret_changed":     http.StatusConflict,
	"rules_changed":      http.StatusConflict,
	"todo_changed":       http.StatusConflict,
	"too_many_todos":     http.StatusTooManyRequests,
	"bad_invite":         http.StatusForbidden,
	"blocked":            http.StatusConflict,
	"outside_change":     http.StatusConflict,
	"not_approved":       http.StatusConflict,
	"too_many_waiting":   http.StatusTooManyRequests,
	"stopped":            http.StatusServiceUnavailable,
	"paused":             http.StatusServiceUnavailable,
}

// approvalBody describes an approval request to the agent that made it.
type approvalBody struct {
	ID       int64     `json:"id"`
	State    string    `json:"state"`
	Action   string    `json:"action"`
	Path     string    `json:"path"`
	Revision int       `json:"revision"`
	Reason   string    `json:"reason"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
	Decided  time.Time `json:"decided,omitzero"`
	Message  string    `json:"message"` // where it stands and what the person does next
}

func (s *server) approvalBody(p store.Approval) approvalBody {
	return approvalBody{p.ID, p.State, p.Action, p.Path, p.Revision, p.Reason, p.Created, p.Expires, p.Decided,
		core.ApprovalMessage(s.text, p)}
}

func (s *server) fail(w http.ResponseWriter, err error) {
	// A change waiting for a person is refused like any other, so no agent
	// mistakes it for done, and the reply carries the request.
	var needed *core.ApprovalNeeded
	if errors.As(err, &needed) {
		s.send(w, http.StatusForbidden, map[string]any{
			"error":    map[string]string{"code": "approval_needed", "message": core.ApprovalNeededMessage(s.text, needed.Request), "detail": err.Error()},
			"approval": s.approvalBody(needed.Request),
		})
		return
	}
	code := core.ErrorCode(err)
	if status, ok := statuses[code]; ok {
		s.problem(w, status, code, err.Error())
		return
	}
	// Unexpected errors are logged here and not described to the caller.
	s.log.Error("request failed", "error", err)
	s.problem(w, http.StatusInternalServerError, core.CodeInternal, "")
}

// decode reads a JSON request body into v. Unknown field names are refused, so
// that a typo such as "contnet" cannot silently do nothing.
func (s *server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	// The size and the text encoding were already checked at the front door.
	data, err := io.ReadAll(r.Body)
	if err == nil {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err = decoder.Decode(v); err == nil {
			if _, extra := decoder.Token(); extra != io.EOF {
				err = errors.New("there is extra text after the JSON")
			}
		}
	}
	if err != nil {
		s.problem(w, http.StatusBadRequest, "invalid", err.Error())
		return false
	}
	return true
}

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	listing, err := s.core.List(auth.Agent(r.Context()), q.Get("folder"), q.Get("recursive") == "true")
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, map[string]any{"folders": listing.Folders, "pages": infos(listing.Pages)})
}

func (s *server) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path    string         `json:"path"`
		Title   string         `json:"title"`
		Content *string        `json:"content"`
		Tags    []string       `json:"tags"`
		Backup  string         `json:"backup_owner"`
		Sources []store.Source `json:"sources"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	if in.Content == nil {
		s.problem(w, http.StatusBadRequest, "invalid", `"content" is required (it may be empty)`)
		return
	}
	result, err := s.core.Create(auth.Agent(r.Context()),
		core.NewPage{Path: in.Path, Title: in.Title, Content: *in.Content, Tags: in.Tags, BackupOwner: in.Backup, Sources: in.Sources})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusCreated, s.page(result))
}

func (s *server) read(w http.ResponseWriter, r *http.Request) {
	result, err := s.core.Read(auth.Agent(r.Context()), r.PathValue("path"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, s.page(result))
}

func (s *server) update(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseRevision int             `json:"base_revision"`
		ID           string          `json:"id"` // optional: the page's ID as the caller read it
		Title        *string         `json:"title"`
		Content      *string         `json:"content"`
		Tags         *[]string       `json:"tags"`
		Owner        *string         `json:"owner"`
		BackupOwner  *string         `json:"backup_owner"`
		Sources      *[]store.Source `json:"sources"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	result, err := s.core.Update(auth.Agent(r.Context()), r.PathValue("path"), in.BaseRevision,
		store.Change{Title: in.Title, Content: in.Content, Tags: in.Tags, Sources: in.Sources, Owner: in.Owner, BackupOwner: in.BackupOwner,
			PageID: in.ID})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, s.page(result))
}

func (s *server) delete(w http.ResponseWriter, r *http.Request) {
	// A missing or garbled number becomes 0, which the core refuses.
	base, _ := strconv.Atoi(r.URL.Query().Get("base_revision"))
	result, err := s.core.Delete(auth.Agent(r.Context()), r.PathValue("path"), base, r.URL.Query().Get("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	body := struct {
		pageInfo
		Warnings []warning `json:"warnings,omitempty"`
	}{pageInfo: info(result.Record)}
	for _, warn := range result.Warnings {
		body.Warnings = append(body.Warnings, warning{warn.Code, warn.Message(s.text)})
	}
	s.send(w, http.StatusOK, body)
}

// versionInfo is one version in a page's history: who saved it, when, and
// what the log says was done at it.
type versionInfo struct {
	Revision  int             `json:"revision"`
	UpdatedBy string          `json:"updated_by"`
	Updated   time.Time       `json:"updated"`
	Changes   []activityEntry `json:"changes"`
}

// revisions lists a page's versions. "revisions" is the bare numbers, as
// before, so clients that read it keep working; "history" adds who, when
// and why (open question 27).
func (s *server) revisions(w http.ResponseWriter, r *http.Request) {
	versions, err := s.core.History(auth.Agent(r.Context()), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	numbers, history := []int{}, []versionInfo{}
	for _, v := range versions {
		changes := []activityEntry{}
		for _, e := range v.Changes {
			changes = append(changes, activityEntry{e.At, e.Agent, e.Action, e.Path, e.PageID, e.Revision, e.Detail})
		}
		numbers = append(numbers, v.Revision)
		history = append(history, versionInfo{v.Revision, v.UpdatedBy, v.Updated, changes})
	}
	s.send(w, http.StatusOK, map[string]any{"revisions": numbers, "history": history})
}

func (s *server) revision(w http.ResponseWriter, r *http.Request) {
	// A page's path here (it has a "/") would be read as an ID and a version:
	// say what the address takes instead of looking for version 0.
	n, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || n < 1 {
		s.problem(w, http.StatusBadRequest, "invalid", "the version must be a whole number, 1 or more: the address is /api/v1/revisions/{page ID}/{number}, with the page's ID, not its path")
		return
	}
	p, err := s.core.Revision(auth.Agent(r.Context()), r.PathValue("id"), n)
	if err != nil {
		s.fail(w, err)
		return
	}
	// Each version keeps its own sources (the store gives [] for none).
	s.send(w, http.StatusOK, pageBody{pageInfo: info(p.Record), Content: p.Content, Sources: p.Sources})
}

func (s *server) trash(w http.ResponseWriter, r *http.Request) {
	records, err := s.core.Trash(auth.Agent(r.Context()))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, map[string]any{"pages": infos(records)})
}

func (s *server) restore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"` // optional: restore somewhere else
	}
	if r.ContentLength != 0 && !s.decode(w, r, &in) {
		return
	}
	result, err := s.core.Restore(auth.Agent(r.Context()), r.PathValue("id"), in.Path)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, s.page(result))
}

// approvalID reads the request number from the address.
func (s *server) approvalID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		s.problem(w, http.StatusBadRequest, "invalid", "the request number must be a whole number, 1 or more")
		return 0, false
	}
	return id, true
}

func (s *server) approval(w http.ResponseWriter, r *http.Request) {
	id, ok := s.approvalID(w, r)
	if !ok {
		return
	}
	p, err := s.core.Approval(auth.Agent(r.Context()), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, s.approvalBody(p))
}

func (s *server) apply(w http.ResponseWriter, r *http.Request) {
	id, ok := s.approvalID(w, r)
	if !ok {
		return
	}
	// Nothing is read from the body: what is applied is what was approved.
	result, err := s.core.ApplyApproval(auth.Agent(r.Context()), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, s.page(result))
}

// stop pulls the kill switch. There is no address that releases it.
func (s *server) stop(w http.ResponseWriter, r *http.Request) {
	stop, err := s.core.Stop(auth.Agent(r.Context()))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, map[string]any{"stopped": true, "since": stop.Since, "by": stop.By,
		"message": s.text.T("stop_pulled")})
}

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 0
	if given := q.Get("limit"); given != "" {
		var err error
		if limit, err = strconv.Atoi(given); err != nil || limit < 1 {
			s.problem(w, http.StatusBadRequest, "invalid", "limit must be a number, 1 or more")
			return
		}
	}
	result, err := s.core.Search(auth.Agent(r.Context()), store.SearchQuery{Text: q.Get("q"), Folder: q.Get("folder"), Tag: q.Get("tag"), Limit: limit})
	if err != nil {
		s.fail(w, err)
		return
	}
	type hit struct {
		pageInfo
		Snippet  string        `json:"snippet,omitempty"`
		Replaced *replacedBody `json:"replaced,omitempty"`
	}
	hits := []hit{}
	for _, h := range result.Hits {
		hits = append(hits, hit{info(h.Record), h.Snippet, replacedOf(result.Replaced[h.ID])})
	}
	out := map[string]any{"results": hits, "partial": result.Partial}
	// Only when the AI helper is on and words were given (M11): otherwise
	// the answer is exactly as before.
	if result.ByMeaning != nil {
		type close struct {
			pageInfo
			Similarity float64       `json:"similarity"`
			Heading    string        `json:"heading,omitempty"`
			Snippet    string        `json:"snippet,omitempty"`
			Replaced   *replacedBody `json:"replaced,omitempty"`
		}
		meaning := []close{}
		for _, h := range result.ByMeaning {
			meaning = append(meaning, close{info(h.Record), h.Similarity, h.Heading, h.Snippet, replacedOf(result.Replaced[h.ID])})
		}
		out["by_meaning"] = meaning
		if result.MeaningNote != nil {
			out["meaning_note"] = s.text.Error(result.MeaningNote)
		}
	}
	s.send(w, http.StatusOK, out)
}

type templateBody struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	BuiltIn     bool     `json:"built_in"`
	Text        string   `json:"text,omitempty"`
}

func templateOf(t core.TemplateInfo) templateBody {
	return templateBody{t.Name, t.Description, append([]string{}, t.Tags...), t.BuiltIn, t.Text}
}

func (s *server) templates(w http.ResponseWriter, r *http.Request) {
	all, err := s.core.Templates(auth.Agent(r.Context()), s.text.Lang())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := []templateBody{}
	for _, t := range all {
		out = append(out, templateOf(t))
	}
	s.send(w, http.StatusOK, map[string]any{"templates": out})
}

func (s *server) template(w http.ResponseWriter, r *http.Request) {
	t, err := s.core.Template(auth.Agent(r.Context()), r.PathValue("name"), s.text.Lang())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, templateOf(t))
}

func (s *server) move(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseRevision int    `json:"base_revision"`
		NewPath      string `json:"new_path"`
		ID           string `json:"id"` // optional: the page's ID as the caller read it
	}
	if !s.decode(w, r, &in) {
		return
	}
	result, err := s.core.Move(auth.Agent(r.Context()), r.PathValue("path"), in.BaseRevision, in.NewPath, in.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, s.page(result))
}

func (s *server) links(w http.ResponseWriter, r *http.Request) {
	got, err := s.core.Links(auth.Agent(r.Context()), r.PathValue("path"))
	if err != nil {
		s.fail(w, err)
		return
	}
	type linkOut struct {
		Path    string `json:"path"`
		Found   bool   `json:"found"`
		MovedTo string `json:"moved_to,omitempty"`
	}
	out := []linkOut{}
	for _, l := range got.Out {
		out = append(out, linkOut{l.Path, l.Found, l.MovedTo})
	}
	body := map[string]any{"path": got.Path, "found": got.Found, "links_to": out,
		"linked_from": infos(got.In), "linked_from_total": got.InTotal}
	if got.MovedTo != "" {
		body["moved_to"] = got.MovedTo
	}
	s.send(w, http.StatusOK, body)
}

type nearCopyBody struct {
	A         pageInfo `json:"a"`
	B         pageInfo `json:"b"`
	Words     float64  `json:"words"`
	ByWords   bool     `json:"by_words"`
	ByMeaning bool     `json:"by_meaning"`
	Meaning   float64  `json:"meaning,omitempty"`
}

type staleTodoBody struct {
	todoSummary
	Days int `json:"days"`
}

type oldSourceBody struct {
	Page   pageInfo     `json:"page"`
	Source store.Source `json:"source"`
	Days   int          `json:"days"`
}

type missingQuoteBody struct {
	Page    pageInfo     `json:"page"`
	Source  store.Source `json:"source"`
	InTrash bool         `json:"in_trash"`
}

type factTwiceBody struct {
	Pages         []pageInfo `json:"pages"`
	Wordings      []string   `json:"wordings"`
	WordingsTotal int        `json:"wordings_total"`
	LeastAlike    float64    `json:"least_alike"`
}

type orphanFolderBody struct {
	Folder   string     `json:"folder"`
	Orphans  int        `json:"orphans"`
	Pages    int        `json:"pages"`
	Examples []pageInfo `json:"examples"`
}

type boilerplateBody struct {
	PagesTotal    int        `json:"pages_total"`
	Examples      []pageInfo `json:"examples"`
	Wording       string     `json:"wording"`
	WordingsTotal int        `json:"wordings_total"`
}

// tidy runs the tidy-up check (M12). It only reports: fixes go through the
// usual routes, with the usual rules.
func (s *server) tidy(w http.ResponseWriter, r *http.Request) {
	got, err := s.core.Tidy(auth.Agent(r.Context()), time.Now())
	if err != nil {
		s.fail(w, err)
		return
	}
	near, stale, old, facts := []nearCopyBody{}, []staleTodoBody{}, []oldSourceBody{}, []factTwiceBody{}
	for _, n := range got.NearCopies {
		near = append(near, nearCopyBody{info(n.A), info(n.B), n.Words, n.ByWords, n.ByMeaning, n.Meaning})
	}
	for _, t := range got.StaleTodos {
		stale = append(stale, staleTodoBody{summarizeTodo(core.TodoView{Todo: t.Todo}), t.Days})
	}
	for _, o := range got.OldSources {
		old = append(old, oldSourceBody{info(o.Page), o.Source, o.Days})
	}
	quotes := []missingQuoteBody{}
	for _, q := range got.MissingQuotes {
		quotes = append(quotes, missingQuoteBody{info(q.Page), q.Source, q.InTrash})
	}
	for _, f := range got.FactsTwice {
		facts = append(facts, factTwiceBody{infos(f.Pages), f.Wordings, f.WordingsTotal, f.LeastAlike})
	}
	folders := []orphanFolderBody{}
	for _, f := range got.OrphanFolders {
		folders = append(folders, orphanFolderBody{f.Folder, len(f.Pages), f.InFolder, infos(f.Examples())})
	}
	boilerplate := []boilerplateBody{}
	for _, b := range got.Boilerplate {
		boilerplate = append(boilerplate, boilerplateBody{len(b.Pages), infos(b.Examples()), b.Wording, b.WordingsTotal})
	}
	s.send(w, http.StatusOK, map[string]any{
		"orphans": infos(got.Orphans), "orphans_alone_total": got.OrphansAloneTotal, "orphans_total": got.OrphansTotal,
		"orphan_folders": folders, "orphan_folders_total": got.OrphanFoldersTotal,
		"near_copies": near, "near_copies_total": got.NearCopiesTotal,
		"stale_todos": stale, "stale_todos_total": got.StaleTodosTotal, "todo_stale_days": got.TodoStaleDays,
		"old_sources": old, "old_sources_total": got.OldSourcesTotal, "source_max_age_days": got.SourceMaxAgeDays,
		"missing_quotes": quotes, "missing_quotes_total": got.MissingQuotesTotal,
		"facts_twice": facts, "facts_twice_total": got.FactsTwiceTotal,
		"boilerplate": boilerplate, "boilerplate_total": got.BoilerplateTotal, "boilerplate_at": core.BoilerplateAt,
		"by_meaning": got.Meaning, "meaning_waiting": got.MeaningWaiting, "dismissed": got.Dismissed,
		"near_copy_at": core.NearCopyAt, "fact_twice_at": core.FactTwiceAt, "alike_at": core.AlikeAt,
		"note": s.text.T("tidy_note"),
	})
}

func (s *server) index(w http.ResponseWriter, r *http.Request) {
	index, err := s.core.Index(auth.Agent(r.Context()), r.URL.Query().Get("folder"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, map[string]any{"markdown": index})
}

func (s *server) tags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.core.Tags(auth.Agent(r.Context()))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, map[string]any{"tags": tags})
}

// JoinPath is the one address that needs no key: it is how a key is obtained.
const JoinPath = "/api/v1/join"

// NewJoin returns the handler that trades an invite code for a key. record is
// told where each try came from and whether it worked, so the front door can
// slow down guessing.
func NewJoin(service *core.Service, text i18n.Printer, log *slog.Logger, record func(remote string, ok bool)) http.Handler {
	s := &server{service, text, log}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code string `json:"code"`
		}
		if !s.decode(w, r, &in) {
			record(r.RemoteAddr, false)
			return
		}
		agent, key, err := s.core.Join(in.Code)
		record(r.RemoteAddr, err == nil)
		if err != nil {
			s.fail(w, err)
			return
		}
		s.send(w, http.StatusCreated, map[string]string{"agent": agent, "key": key})
	})
}

func (s *server) agents(w http.ResponseWriter, r *http.Request) {
	names, err := s.core.AgentNames()
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, map[string]any{"you": auth.Agent(r.Context()), "agents": names})
}

type activityEntry struct {
	At       time.Time `json:"at"`
	Agent    string    `json:"agent"`
	Action   string    `json:"action"`
	Path     string    `json:"path,omitempty"`
	PageID   string    `json:"page_id,omitempty"`
	Revision int       `json:"revision,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}

func (s *server) activity(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if given := r.URL.Query().Get("limit"); given != "" {
		var err error
		if limit, err = strconv.Atoi(given); err != nil || limit < 1 {
			s.problem(w, http.StatusBadRequest, "invalid", "limit must be a number, 1 or more")
			return
		}
	}
	entries, err := s.core.Activity(auth.Agent(r.Context()), r.URL.Query().Get("agent"), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := []activityEntry{}
	for _, e := range entries {
		out = append(out, activityEntry{e.At, e.Agent, e.Action, e.Path, e.PageID, e.Revision, e.Detail})
	}
	s.send(w, http.StatusOK, map[string]any{"activity": out})
}

type secretInfo struct {
	Name    string    `json:"name"`
	Creator string    `json:"creator"`
	Version int       `json:"version"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	CanRead bool      `json:"can_read"`
}

func secretBody(i core.SecretInfo) secretInfo {
	return secretInfo{i.Name, i.Creator, i.Version, i.Created, i.Updated, i.CanRead}
}

// secrets lists secrets by name. No value is ever listed.
func (s *server) secrets(w http.ResponseWriter, r *http.Request) {
	all, err := s.core.ListSecrets(auth.Agent(r.Context()))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := []secretInfo{}
	for _, i := range all {
		out = append(out, secretBody(i))
	}
	s.send(w, http.StatusOK, map[string]any{"secrets": out})
}

// createSecret stores a secret. The reply never repeats the value.
func (s *server) createSecret(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	info, err := s.core.CreateSecret(auth.Agent(r.Context()), in.Name, in.Value)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusCreated, secretBody(info))
}

// readSecret returns a value to an agent allowed to read it.
func (s *server) readSecret(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	value, err := s.core.ReadSecret(auth.Agent(r.Context()), name)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, map[string]string{"name": name, "value": value})
}

// changeSecret asks a person to change a secret's value. It always waits for
// a person, so the answer is always 403 approval_needed, with the request.
func (s *server) changeSecret(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Value string `json:"value"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	s.fail(w, s.core.ChangeSecret(auth.Agent(r.Context()), r.PathValue("name"), in.Value))
}

// proposeRules asks a person to save text for one of their rule packs. It
// always answers approval_needed, or a refusal: nothing changes here.
func (s *server) proposeRules(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Text   string `json:"text"`
		Reason string `json:"reason"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	s.fail(w, s.core.ProposeRules(auth.Agent(r.Context()), in.Name, in.Text, in.Reason))
}

// askSecretAccess asks a person to let this agent read a secret.
func (s *server) askSecretAccess(w http.ResponseWriter, r *http.Request) {
	s.fail(w, s.core.AskSecretAccess(auth.Agent(r.Context()), r.PathValue("name")))
}

type todoPage struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	InTrash bool   `json:"in_trash"`
}

type todoSummary struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	CreatedBy string    `json:"created_by"`
	For       string    `json:"for"` // empty means any agent
	State     string    `json:"state"`
	TakenBy   string    `json:"taken_by"`
	Updated   time.Time `json:"updated"`
	UpdatedBy string    `json:"updated_by"`
}

type todoBody struct {
	todoSummary
	Note    string     `json:"note"`
	Reply   string     `json:"reply"` // the note left with the latest change
	Pages   []todoPage `json:"pages"`
	Created time.Time  `json:"created"`
}

func summarizeTodo(v core.TodoView) todoSummary {
	return todoSummary{v.ID, v.Title, v.CreatedBy, v.For, v.State, v.TakenBy, v.Updated, v.UpdatedBy}
}

func fullTodo(v core.TodoView) todoBody {
	out := todoBody{summarizeTodo(v), v.Note, v.Reply, []todoPage{}, v.Created}
	for _, p := range v.PageList {
		out.Pages = append(out.Pages, todoPage{p.ID, p.Path, p.InTrash})
	}
	return out
}

// todos lists to-dos, newest first, without their notes.
func (s *server) todos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 0
	if given := q.Get("limit"); given != "" {
		var err error
		if limit, err = strconv.Atoi(given); err != nil || limit < 1 {
			s.problem(w, http.StatusBadRequest, "invalid", "limit must be a number, 1 or more")
			return
		}
	}
	list, total, err := s.core.Todos(auth.Agent(r.Context()), store.TodoQuery{State: q.Get("state"), For: q.Get("for"),
		CreatedBy: q.Get("created_by"), TakenBy: q.Get("taken_by"), Limit: limit})
	if err != nil {
		s.fail(w, err)
		return
	}
	out := []todoSummary{}
	for _, v := range list {
		out = append(out, summarizeTodo(v))
	}
	s.send(w, http.StatusOK, map[string]any{"todos": out, "total": total})
}

type newTodo struct {
	Title string   `json:"title"`
	Note  string   `json:"note"`
	For   string   `json:"for"`
	Pages []string `json:"pages"`
}

func (s *server) addTodo(w http.ResponseWriter, r *http.Request) {
	s.newTodo(w, r, s.core.AddTodo)
}

// handOff is addTodo for one other agent.
func (s *server) handOff(w http.ResponseWriter, r *http.Request) {
	s.newTodo(w, r, s.core.HandOff)
}

func (s *server) newTodo(w http.ResponseWriter, r *http.Request, add func(string, core.NewTodo) (core.TodoView, error)) {
	var in newTodo
	if !s.decode(w, r, &in) {
		return
	}
	v, err := add(auth.Agent(r.Context()), core.NewTodo{Title: in.Title, Note: in.Note, For: in.For, Pages: in.Pages})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusCreated, fullTodo(v))
}

func (s *server) todoID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		s.problem(w, http.StatusNotFound, "not_found", "a to-do number is a whole number, 1 or more")
		return 0, false
	}
	return id, true
}

func (s *server) todo(w http.ResponseWriter, r *http.Request) {
	id, ok := s.todoID(w, r)
	if !ok {
		return
	}
	v, err := s.core.Todo(auth.Agent(r.Context()), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, fullTodo(v))
}

// updateTodo takes, gives back, finishes or cancels a to-do. The body, which
// may be left out, carries a note.
func (s *server) updateTodo(w http.ResponseWriter, r *http.Request) {
	id, ok := s.todoID(w, r)
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if r.ContentLength != 0 && !s.decode(w, r, &in) {
		return
	}
	v, err := s.core.UpdateTodo(auth.Agent(r.Context()), id, r.PathValue("action"), in.Note)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.send(w, http.StatusOK, fullTodo(v))
}

type ruleBody struct {
	Name        string `json:"name"`
	BuiltIn     bool   `json:"built_in"`
	ForEveryone bool   `json:"for_everyone"`
	Text        string `json:"text"`
}

// sessionTodo is a to-do with the start of its note and reply.
type sessionTodo struct {
	todoBody
	Cut bool `json:"cut"` // one of them is longer: read the to-do
}

type todoListBody struct {
	// Note says that agents wrote the to-dos, when the list holds one, as
	// briefBody's does for the current work (M15). Over MCP an agent is told
	// when it connects. It comes before the to-dos, so that it is read first.
	Note  string        `json:"note,omitempty"`
	Todos []sessionTodo `json:"todos"`
	Total int           `json:"total"`
}

func (s *server) todoListOf(l core.TodoList) todoListBody {
	out := todoListBody{Todos: []sessionTodo{}, Total: l.Total}
	if len(l.Todos) > 0 {
		out.Note = s.text.T("todos_note")
	}
	for _, v := range l.Todos {
		out.Todos = append(out.Todos, sessionTodo{fullTodo(v.TodoView), v.Cut})
	}
	return out
}

type listedPage struct {
	pageInfo
	Replaced *replacedBody `json:"replaced,omitempty"`
}

type pageListBody struct {
	Pages []listedPage `json:"pages"`
	Total int          `json:"total"`
}

func pageListOf(l core.PageList) pageListBody {
	out := pageListBody{Pages: []listedPage{}, Total: l.Total}
	for _, r := range l.Pages {
		out.Pages = append(out.Pages, listedPage{info(r), replacedOf(l.Replaced[r.ID])})
	}
	return out
}

// briefPage is one page of the current work, with the text there was room for.
type briefPage struct {
	Path    string    `json:"path"`
	Title   string    `json:"title"`
	Updated time.Time `json:"updated"`
	Text    string    `json:"text"`
	Cut     bool      `json:"cut"`
}

type briefBody struct {
	// Note says that agents wrote the texts, when there is one. Over MCP an
	// agent is told when it connects; here nothing else would say so. It comes
	// before the texts, so that it is read first.
	Note  string      `json:"note,omitempty"`
	Pages []briefPage `json:"pages"`
	Total int         `json:"total"`
}

func (s *server) briefOf(b core.Brief) briefBody {
	out := briefBody{Pages: []briefPage{}, Total: b.Total}
	if len(b.Pages) > 0 {
		out.Note = s.text.T("brief_note")
	}
	for _, p := range b.Pages {
		out.Pages = append(out.Pages, briefPage{p.Path, p.Title, p.Updated, p.Text, p.Cut})
	}
	return out
}

// start is the session start summary: an agent's rules, the current work, its
// inbox, what became of work it handed off, its waiting requests, and what others
// changed since it last started. It records that the agent started now.
func (s *server) start(w http.ResponseWriter, r *http.Request) {
	got, err := s.core.StartSession(auth.Agent(r.Context()), s.text.Lang())
	if err != nil {
		s.fail(w, err)
		return
	}
	rules := []ruleBody{}
	for _, rule := range got.Rules {
		rules = append(rules, ruleBody{rule.Name, rule.BuiltIn, rule.ForEveryone, rule.Text})
	}
	approvals := []approvalBody{}
	for _, p := range got.Approvals {
		approvals = append(approvals, s.approvalBody(p))
	}
	changes := []activityEntry{}
	for _, e := range got.Changes {
		changes = append(changes, activityEntry{e.At, e.Agent, e.Action, e.Path, e.PageID, e.Revision, e.Detail})
	}
	body := map[string]any{"you": got.You, "rights": got.Rights, "last_session": got.LastSession, "since": got.Since,
		"current_work": s.briefOf(got.CurrentWork), "rules": rules, "inbox": s.todoListOf(got.Inbox), "for_anyone": s.todoListOf(got.ForAnyone), "news": s.todoListOf(got.News),
		"approvals": approvals, "shared_folders": append([]string{}, got.Shared...), "changes": changes, "changes_total": got.ChangesTotal,
		"decisions": pageListOf(got.Decisions), "mistakes": pageListOf(got.Mistakes)}
	if got.LastSession.IsZero() {
		body["last_session"] = nil
	}
	if !got.CanReadPages {
		body["note"] = s.text.T("session_no_pages")
	}
	s.send(w, http.StatusOK, body)
}
