// Package web is the person's read-only web page (M9). It only reads: it
// answers GET and HEAD, never changes anything, and loads nothing from the
// internet. A browser gets in only with a one-time link from "fipni web", a
// person's command on Fipni's computer; an agent's key never opens it.
package web

import (
	"bytes"
	"cmp"
	"embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// Prefix is where the web page lives. LoginPath is where a link from
// "fipni web" leads.
const (
	Prefix    = "/web/"
	LoginPath = Prefix + "login"

	stylePath   = Prefix + "style.css"
	browsePath  = Prefix + "browse/"
	pagePath    = Prefix + "page/"
	historyPath = Prefix + "history/"
	versionPath = Prefix + "version/"
)

// CookieName holds the browser's session.
const CookieName = "fipni_web"

// Failed logins allowed in each loginWindow, from one address and from all
// addresses together.
const (
	maxLoginFailures    = 10
	maxAllLoginFailures = 100
	loginWindow         = time.Minute
)

// MeterDays is how far back the token meter page looks.
const MeterDays = 30

//go:embed templates/*.html static/style.css
var files embed.FS

type handler struct {
	core   *core.Service
	text   i18n.Printer
	log    *slog.Logger
	logins *auth.Limiter
	pages  map[string]*template.Template
	routes *http.ServeMux
	style  []byte
}

// New returns the web page's handler, for every address under Prefix.
func New(service *core.Service, text i18n.Printer, log *slog.Logger) http.Handler {
	h := &handler{core: service, text: text, log: log,
		logins: &auth.Limiter{Max: maxLoginFailures, MaxAll: maxAllLoginFailures, Window: loginWindow}, pages: map[string]*template.Template{}}
	funcs := template.FuncMap{
		"t":           text.T,
		"when":        when,
		"who":         func(name string) string { return cmp.Or(name, "-") },
		"join":        func(s []string) string { return strings.Join(s, ", ") },
		"base":        path.Base,
		"minus":       func(a, b int) int { return a - b },
		"tokens":      func(in, out int64) int64 { return core.EstimateTokens(in + out) },
		"pagehref":    func(p string) string { return pagePath + links.EscapePath(p) },
		"folderhref":  func(p string) string { return browsePath + links.EscapePath(p) },
		"historyhref": func(id string) string { return historyPath + id },
		"versionhref": func(id string, n int) string { return versionPath + id + "/" + strconv.Itoa(n) },
		// The tidy-up check (M12): a warning's code, for "fipni tidy dismiss",
		// and the cut-offs it uses.
		"orphancode":  core.OrphanCode,
		"nearcopyat":  func() float64 { return core.NearCopyAt },
		"facttwiceat": func() float64 { return core.FactTwiceAt },
		"alikeat":     func() float64 { return core.AlikeAt },

		// The fewest pages a line of boilerplate is on, and the fewest orphans
		// a folder needs for a line of its own (M13).
		"boilerplateat":  func() int { return core.BoilerplateAt },
		"orphanfolderat": func() int { return core.OrphanFolderAt },
		"plus":           func(a, b int) int { return a + b },
	}
	for _, name := range []string{"message", "browse", "page", "history", "health", "meter"} {
		h.pages[name] = template.Must(template.New(name).Funcs(funcs).ParseFS(files, "templates/layout.html", "templates/"+name+".html"))
	}
	h.style, _ = files.ReadFile("static/style.css")

	h.routes = http.NewServeMux()
	h.routes.HandleFunc("GET "+Prefix+"{$}", h.browse)
	h.routes.HandleFunc("GET "+browsePath+"{folder...}", h.browse)
	h.routes.HandleFunc("GET "+pagePath+"{path...}", h.page)
	h.routes.HandleFunc("GET "+historyPath+"{id}", h.history)
	h.routes.HandleFunc("GET "+versionPath+"{id}/{n}", h.version)
	h.routes.HandleFunc("GET "+Prefix+"health", h.health)
	h.routes.HandleFunc("GET "+Prefix+"meter", h.meter)
	h.routes.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { h.message(w, http.StatusNotFound, "web_not_found", true) })
	return h
}

// when shows a time on this computer's clock, to the minute.
func when(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	// Nothing from elsewhere, no scripts, no forms, and no showing this page
	// inside another site's.
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "no-referrer")

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		header.Set("Allow", "GET, HEAD")
		h.message(w, http.StatusMethodNotAllowed, "web_read_only", false)
		return
	}
	switch r.URL.Path {
	case LoginPath:
		h.login(w, r)
		return
	case stylePath: // the look of the page holds nothing private
		header.Set("Content-Type", "text/css; charset=utf-8")
		w.Write(h.style)
		return
	}
	cookie, err := r.Cookie(CookieName)
	ok := false
	if err == nil {
		if ok, err = h.core.WebSession(cookie.Value); err != nil {
			h.failed(w, err)
			return
		}
	}
	if !ok {
		h.message(w, http.StatusUnauthorized, "web_login_needed", false)
		return
	}
	h.routes.ServeHTTP(w, r)
}

// login trades the code in a link from "fipni web" for a session cookie,
// then sends the browser on to the page, so the used code does not stay in
// the address bar.
func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	if !h.logins.Allowed(r.RemoteAddr) {
		w.Header().Set("Retry-After", "60")
		h.message(w, http.StatusTooManyRequests, "web_slow_down", false)
		return
	}
	session, expires, err := h.core.WebLogin(r.URL.Query().Get("code"))
	h.logins.Record(r.RemoteAddr, err == nil)
	switch {
	case errors.Is(err, store.ErrBadLogin):
		h.message(w, http.StatusForbidden, "web_login_bad", false)
		return
	case err != nil:
		h.failed(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: session, Path: Prefix, Expires: expires,
		HttpOnly: true,                 // no script can read it
		Secure:   r.TLS != nil,         // over the encrypted address, never sent without encryption
		SameSite: http.SameSiteLaxMode, // sent when following a link, not with requests other sites make
	})
	http.Redirect(w, r, Prefix, http.StatusSeeOther)
}

// view is what every page template gets.
type view struct {
	Lang, Title string
	LoggedIn    bool
	Data        any
}

func (h *handler) show(w http.ResponseWriter, status int, name, title string, loggedIn bool, data any) {
	var page bytes.Buffer
	if err := h.pages[name].ExecuteTemplate(&page, "layout", view{h.text.Lang(), title, loggedIn, data}); err != nil {
		h.log.Error("could not show a web page", "page", name, "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(page.Bytes()) // nothing to do if the browser has gone
}

// message shows one sentence, in the person's language.
func (h *handler) message(w http.ResponseWriter, status int, key string, loggedIn bool) {
	h.show(w, status, "message", "", loggedIn, h.text.T(key))
}

// failed shows "not found" for what is not there, and logs anything else.
func (h *handler) failed(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidPath) {
		h.message(w, http.StatusNotFound, "web_not_found", true)
		return
	}
	h.log.Error("the web page could not read something", "error", err)
	h.message(w, http.StatusInternalServerError, "web_error", true)
}

type browseData struct {
	Folder  string
	Crumbs  []string // the folders above it, top first, then itself
	Listing core.Listing
}

func (h *handler) browse(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("folder")
	listing, err := h.core.PersonList(folder)
	if err != nil && !(folder == "" && errors.Is(err, store.ErrNotFound)) {
		h.failed(w, err)
		return
	}
	data := browseData{Folder: folder, Listing: listing}
	if folder != "" {
		parts := strings.Split(folder, "/")
		for i := range parts {
			data.Crumbs = append(data.Crumbs, strings.Join(parts[:i+1], "/"))
		}
	}
	h.show(w, http.StatusOK, "browse", cmp.Or(folder, h.text.T("web_title_top")), true, data)
}

type pageData struct {
	Page      store.Page
	HTML      template.HTML
	MovedFrom string
	Replaced  *core.Replaced     // the whole page no longer holds; not for an earlier version
	Shares    []core.FolderShare // the shared folders it is in; not for an earlier version
	// Current is set for an earlier version: the page's version now, and
	// where it is.
	Current     int
	CurrentPath string
}

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	p, err := h.core.PersonRead(r.PathValue("path"))
	if err != nil {
		h.failed(w, err)
		return
	}
	shares, err := h.core.PersonShares(p.Path)
	if err != nil {
		h.failed(w, err)
		return
	}
	h.showPage(w, pageData{Page: p.Page, MovedFrom: p.MovedFrom, Replaced: p.Replaced, Shares: shares})
}

func (h *handler) showPage(w http.ResponseWriter, data pageData) {
	html, err := render(data.Page.Content)
	if err != nil {
		h.failed(w, err)
		return
	}
	data.HTML = html
	h.show(w, http.StatusOK, "page", data.Page.Title, true, data)
}

type historyData struct {
	ID, Title string
	Path      string // empty when the page is in the trash
	Versions  []store.Version
}

func (h *handler) history(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	versions, err := h.core.PersonHistory(id)
	if err == nil && len(versions) == 0 {
		err = store.ErrNotFound
	}
	if err != nil {
		h.failed(w, err)
		return
	}
	latest, err := h.core.PersonRevision(id, versions[len(versions)-1].Revision)
	if err != nil {
		h.failed(w, err)
		return
	}
	data := historyData{ID: id, Title: latest.Title, Versions: versions}
	if now, err := h.core.PersonRead(latest.Path); err == nil && now.ID == id {
		data.Path = now.Path
	}
	h.show(w, http.StatusOK, "history", h.text.T("web_history_title", latest.Title), true, data)
}

func (h *handler) version(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		h.failed(w, store.ErrNotFound)
		return
	}
	old, err := h.core.PersonRevision(id, n)
	if err != nil {
		h.failed(w, err)
		return
	}
	versions, err := h.core.PersonHistory(id)
	if err != nil {
		h.failed(w, err)
		return
	}
	data := pageData{Page: old}
	if latest := versions[len(versions)-1].Revision; latest != n { // there is at least version n
		data.Current = latest
		if now, err := h.core.PersonRead(old.Path); err == nil && now.ID == id {
			data.CurrentPath = now.Path
		}
	}
	h.showPage(w, data)
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	report, err := h.core.PersonHealth(time.Now())
	if err != nil {
		h.failed(w, err)
		return
	}
	h.show(w, http.StatusOK, "health", h.text.T("web_health_title"), true, report)
}

type meterData struct {
	Days   int
	Rows   []store.MeterDay
	Totals []store.MeterDay // one per agent, Day empty
}

func (h *handler) meter(w http.ResponseWriter, r *http.Request) {
	rows, err := h.core.PersonMeter(MeterDays)
	if err != nil {
		h.failed(w, err)
		return
	}
	data := meterData{Days: MeterDays, Rows: rows}
	at := map[string]int{}
	for _, row := range rows {
		i, ok := at[row.Agent]
		if !ok {
			i = len(data.Totals)
			at[row.Agent] = i
			data.Totals = append(data.Totals, store.MeterDay{Agent: row.Agent})
		}
		data.Totals[i].CharsIn += row.CharsIn
		data.Totals[i].CharsOut += row.CharsOut
	}
	slices.SortFunc(data.Totals, func(a, b store.MeterDay) int { return strings.Compare(a.Agent, b.Agent) })
	h.show(w, http.StatusOK, "meter", h.text.T("web_meter_title"), true, data)
}
