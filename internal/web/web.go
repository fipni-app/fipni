// Package web is the person's web page (M9). Viewing only reads: GET and HEAD
// never change anything, and the page loads nothing from the internet. A
// browser gets in only with a one-time link from "fipni web", a person's
// command on Fipni's computer; an agent's key never opens it. The changes it
// can make, all by POST and only for that person's session, are hiding a
// tidy-up warning the person has checked, logging that browser out, and
// choosing a light or dark look.
package web

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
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
	healthPath  = Prefix + "health"
	dismissPath = Prefix + "health/dismiss"
	searchPath  = Prefix + "search"
	logoutPath  = Prefix + "logout"
	themePath   = Prefix + "theme"
)

// maxFormBytes is the most a logout or theme form may send. A dismiss form
// may send up to maxDismissBytes: its target is the paths of a warning's pages,
// at most 4 of up to 800 bytes each (a fact written twice), and a browser
// sends each byte of a letter such as "ñ" as 3 characters ("%C3%B1"), about
// 9.6 KB.
const (
	maxFormBytes    = 4 << 10
	maxDismissBytes = 16 << 10
)

// CookieName holds the browser's session. ThemeCookie holds a chosen light or
// dark look; with no cookie the page follows the browser's own setting.
const (
	CookieName  = "fipni_web"
	ThemeCookie = "fipni_theme"
)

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
	core    *core.Service
	proxies []netip.Prefix // trusted_proxies
	text    i18n.Printer
	log     *slog.Logger
	logins  *auth.Limiter
	pages   map[string]*template.Template
	routes  *http.ServeMux
	style   []byte
}

// New returns the web page's handler, for every address under Prefix.
func New(service *core.Service, text i18n.Printer, log *slog.Logger) http.Handler {
	h := &handler{core: service, proxies: service.TrustedProxies(), text: text, log: log,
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
		"orphanabout": core.OrphanAbout,
		"orphankind":  func() string { return core.TidyOrphan },
		"nearcopyat":  func() float64 { return core.NearCopyAt },
		"facttwiceat": func() float64 { return core.FactTwiceAt },
		"alikeat":     func() float64 { return core.AlikeAt },

		// The fewest pages a line of boilerplate is on, and the fewest orphans
		// a folder needs for a line of its own (M13).
		"boilerplateat":  func() int { return core.BoilerplateAt },
		"orphanfolderat": func() int { return core.OrphanFolderAt },
		"plus":           func(a, b int) int { return a + b },
		"highlight":      highlight,
	}
	for _, name := range []string{"message", "browse", "page", "history", "health", "meter", "search"} {
		h.pages[name] = template.Must(template.New(name).Funcs(funcs).ParseFS(files, "templates/layout.html", "templates/nav.html", "templates/"+name+".html"))
	}
	h.style, _ = files.ReadFile("static/style.css")

	h.routes = http.NewServeMux()
	h.routes.HandleFunc("GET "+Prefix+"{$}", h.browse)
	h.routes.HandleFunc("GET "+browsePath+"{folder...}", h.browse)
	h.routes.HandleFunc("GET "+pagePath+"{path...}", h.page)
	h.routes.HandleFunc("GET "+historyPath+"{id}", h.history)
	h.routes.HandleFunc("GET "+versionPath+"{id}/{n}", h.version)
	h.routes.HandleFunc("GET "+healthPath, h.health)
	h.routes.HandleFunc("GET "+searchPath, h.search)
	h.routes.HandleFunc("GET "+Prefix+"meter", h.meter)
	h.routes.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		h.message(w, r, http.StatusNotFound, "web_not_found", true)
	})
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
	// Nothing from elsewhere, no scripts, and no showing this page inside
	// another site's. Forms may post only back to this site. No address of
	// this page is told to another site; "same-origin", not "no-referrer",
	// because under "no-referrer" browsers send "Origin: null" with this
	// site's own forms, and sameSitePost could not tell them from another site's.
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "same-origin")

	switch r.URL.Path {
	case LoginPath:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			header.Set("Allow", "GET, HEAD")
			h.message(w, r, http.StatusMethodNotAllowed, "web_read_only", false)
			return
		}
		h.login(w, r)
		return
	case stylePath: // the look of the page holds nothing private
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			header.Set("Allow", "GET, HEAD")
			h.message(w, r, http.StatusMethodNotAllowed, "web_read_only", false)
			return
		}
		header.Set("Content-Type", "text/css; charset=utf-8")
		w.Write(h.style)
		return
	}

	session, owner, err := h.session(r)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	if r.URL.Path == dismissPath {
		h.dismiss(w, r, session, owner)
		return
	}
	if r.URL.Path == logoutPath {
		h.logout(w, r, session, owner)
		return
	}
	if r.URL.Path == themePath {
		h.theme(w, r, session, owner)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		header.Set("Allow", "GET, HEAD")
		h.message(w, r, http.StatusMethodNotAllowed, "web_read_only", false)
		return
	}
	if !owner {
		h.message(w, r, http.StatusUnauthorized, "web_login_needed", false)
		return
	}
	h.routes.ServeHTTP(w, r)
}

// session is the browser's web session, if the cookie holds a live one. Every
// live session from "fipni web" is the person's: there is no other web login.
func (h *handler) session(r *http.Request) (session string, owner bool, err error) {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return "", false, nil
	}
	_, ok, err := h.core.WebSession(cookie.Value)
	if err != nil || !ok {
		return "", false, err
	}
	return cookie.Value, true, nil
}

// login trades the code in a link from "fipni web" for a session cookie,
// then sends the browser on to the page, so the used code does not stay in
// the address bar.
func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	from := limiterKey(clientAddress(r, h.proxies))
	if !h.logins.Allowed(from) {
		w.Header().Set("Retry-After", "60")
		h.message(w, r, http.StatusTooManyRequests, "web_slow_down", false)
		return
	}
	session, expires, err := h.core.WebLogin(r.URL.Query().Get("code"), h.client(r))
	h.logins.Record(from, err == nil)
	switch {
	case errors.Is(err, store.ErrBadLogin):
		h.message(w, r, http.StatusForbidden, "web_login_bad", false)
		return
	case err != nil:
		h.failed(w, r, err)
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

// client is what is known about the browser making a request.
func (h *handler) client(r *http.Request) core.WebClient {
	c := core.WebClient{}
	if addr := clientAddress(r, h.proxies); addr.IsValid() {
		c.Address = addr.String()
	}
	return c
}

// view is what every page template gets.
type view struct {
	Lang, Title string
	LoggedIn    bool
	Owner       bool
	CSRF        string
	Query       string
	Theme       string // "light", "dark", or "" to follow the browser
	Next        string
	Crumbs      []crumb
	Tree        navFolder
	Data        any
	at          place
}

// place is where what a page shows is: the folder being browsed, or the page
// being read. The handler sets it from what it found, never from the address
// asked for, so a moved page's breadcrumbs and sidebar show where it is now.
type place struct {
	Home      bool   // the top of the web page
	Folder    string // a folder being browsed
	Page      string // a page, by its path now
	PageTitle string
	// Inside names a part of Page, such as its history, for the last
	// breadcrumb; "" is the page itself.
	Inside string
}

type crumb struct {
	Name, Href string
	Here       bool
}

type navPage struct {
	Title, Path string
	Here        bool
}

type navFolder struct {
	Name, Path string
	Here, Open bool
	Folders    []navFolder
	Pages      []navPage
}

func (h *handler) show(w http.ResponseWriter, r *http.Request, status int, name, title string, loggedIn bool, data any) {
	h.showView(w, r, status, name, view{Lang: h.text.Lang(), Title: title, LoggedIn: loggedIn, Data: data})
}

// showAt shows a signed-in person's page about a place.
func (h *handler) showAt(w http.ResponseWriter, r *http.Request, name, title string, at place, data any) {
	h.showView(w, r, http.StatusOK, name, view{Lang: h.text.Lang(), Title: title, LoggedIn: true, at: at, Data: data})
}

func (h *handler) showView(w http.ResponseWriter, r *http.Request, status int, name string, v view) {
	v.Theme = chosenTheme(r)
	// The breadcrumbs, the sidebar and the theme buttons' way back are only
	// on a signed-in person's page, so they are worked out only for a live
	// session: a request from anyone else, however long its address, costs
	// no more than the short page it gets.
	if v.LoggedIn {
		if session, owner, err := h.session(r); err == nil && owner {
			v.Next = safeNext(r.URL.RequestURI())
			v.Crumbs = h.crumbs(v.at, v.Title)
			v.CSRF = csrfToken(session)
			v.Owner = owner
			if pages, err := h.core.PersonPages(); err == nil {
				v.Tree = buildNav(pages, v.at.folder(), v.at.Page)
			}
		}
	}
	var page bytes.Buffer
	if err := h.pages[name].ExecuteTemplate(&page, "layout", v); err != nil {
		h.log.Error("could not show a web page", "page", name, "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(page.Bytes()) // nothing to do if the browser has gone
}

// message shows one sentence, in the person's language.
func (h *handler) message(w http.ResponseWriter, r *http.Request, status int, key string, loggedIn bool) {
	h.show(w, r, status, "message", "", loggedIn, h.text.T(key))
}

// failed shows "not found" for what is not there, and logs anything else.
func (h *handler) failed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidPath) {
		h.message(w, r, http.StatusNotFound, "web_not_found", true)
		return
	}
	h.log.Error("the web page could not read something", "error", err)
	h.message(w, r, http.StatusInternalServerError, "web_error", true)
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
		h.failed(w, r, err)
		return
	}
	data := browseData{Folder: folder, Listing: listing}
	if folder != "" {
		parts := strings.Split(folder, "/")
		for i := range parts {
			data.Crumbs = append(data.Crumbs, strings.Join(parts[:i+1], "/"))
		}
	}
	h.showAt(w, r, "browse", cmp.Or(folder, h.text.T("web_title_top")), place{Home: folder == "", Folder: folder}, data)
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
		h.failed(w, r, err)
		return
	}
	shares, err := h.core.PersonShares(p.Path)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	h.showPage(w, r, pageData{Page: p.Page, MovedFrom: p.MovedFrom, Replaced: p.Replaced, Shares: shares},
		place{Page: p.Path, PageTitle: p.Title})
}

func (h *handler) showPage(w http.ResponseWriter, r *http.Request, data pageData, at place) {
	html, err := render(data.Page.Content)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	data.HTML = html
	h.showAt(w, r, "page", data.Page.Title, at, data)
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
		h.failed(w, r, err)
		return
	}
	latest, err := h.core.PersonRevision(id, versions[len(versions)-1].Revision)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	data := historyData{ID: id, Title: latest.Title, Versions: versions}
	title := h.text.T("web_history_title", latest.Title)
	var at place // none for a page in the trash
	if now, err := h.core.PersonRead(latest.Path); err == nil && now.ID == id {
		data.Path = now.Path
		at = place{Page: now.Path, PageTitle: now.Title, Inside: title}
	}
	h.showAt(w, r, "history", title, at, data)
}

func (h *handler) version(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		h.failed(w, r, store.ErrNotFound)
		return
	}
	old, err := h.core.PersonRevision(id, n)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	versions, err := h.core.PersonHistory(id)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	data := pageData{Page: old}
	latest := old
	if last := versions[len(versions)-1].Revision; last != n { // there is at least version n
		data.Current = last
		if latest, err = h.core.PersonRevision(id, last); err != nil {
			h.failed(w, r, err)
			return
		}
	}
	var at place // none for a page in the trash
	if now, err := h.core.PersonRead(latest.Path); err == nil && now.ID == id {
		if data.Current != 0 {
			data.CurrentPath = now.Path
		}
		at = place{Page: now.Path, PageTitle: now.Title, Inside: h.text.T("web_version_crumb", n)}
	}
	h.showPage(w, r, data, at)
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	report, err := h.core.PersonHealth(time.Now())
	if err != nil {
		h.failed(w, r, err)
		return
	}
	h.show(w, r, http.StatusOK, "health", h.text.T("web_health_title"), true, report)
}

// dismiss hides one tidy-up warning. Only the person's session may do it, and
// only by POST from this site, with the session's CSRF token, the warning's
// kind and what it is about. Viewing stays read-only.
func (h *handler) dismiss(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		h.message(w, r, http.StatusMethodNotAllowed, "web_read_only", owner)
		return
	}
	if !owner {
		h.message(w, r, http.StatusUnauthorized, "web_login_needed", false)
		return
	}
	if !sameSitePost(r) {
		h.message(w, r, http.StatusForbidden, "web_dismiss_refused", true)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDismissBytes)
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "web_dismiss_refused", true)
		return
	}
	if !csrfOK(session, r.PostForm.Get("csrf")) {
		h.message(w, r, http.StatusForbidden, "web_dismiss_refused", true)
		return
	}
	err := h.core.PersonDismissTidy(r.PostForm.Get("code"), r.PostForm.Get("kind"), r.PostForm.Get("target"), time.Now())
	if errors.Is(err, core.ErrTidyMismatch) || errors.Is(err, core.ErrNoTidyCode) {
		h.message(w, r, http.StatusBadRequest, "web_dismiss_refused", true)
		return
	}
	if err != nil {
		h.failed(w, r, err)
		return
	}
	http.Redirect(w, r, healthPath, http.StatusSeeOther)
}

// logout ends this browser's session. Only the person's session may do it,
// and only by POST from this site, with the session's CSRF token. The cookie
// is cleared, and the old one no longer opens the page.
func (h *handler) logout(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		h.message(w, r, http.StatusMethodNotAllowed, "web_read_only", owner)
		return
	}
	if !owner {
		h.message(w, r, http.StatusUnauthorized, "web_login_needed", false)
		return
	}
	if !sameSitePost(r) {
		h.message(w, r, http.StatusForbidden, "web_logout_refused", true)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "web_logout_refused", true)
		return
	}
	if !csrfOK(session, r.PostForm.Get("csrf")) {
		h.message(w, r, http.StatusForbidden, "web_logout_refused", true)
		return
	}
	if err := h.core.WebLogout(session); err != nil {
		h.failed(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: Prefix, MaxAge: -1, Expires: time.Unix(0, 0),
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
	h.message(w, r, http.StatusOK, "web_logged_out", false)
}

type searchHit struct {
	Path, Title, Snippet string
	Replaced             *core.Replaced
}

type meaningHit struct {
	Path, Title, Heading, Snippet string
	Similarity                    float64
	Replaced                      *core.Replaced
}

type searchData struct {
	Query       string
	Empty       bool
	TooLong     bool
	Asked       bool
	Partial     bool
	Hits        []searchHit
	MeaningOn   bool
	ByMeaning   []meaningHit
	MeaningNote string
	// MeaningFailed: the search by meaning did not run, so finding nothing
	// close says nothing.
	MeaningFailed bool
}

// search finds pages for the signed-in person. It only reads: GET never
// changes anything. Empty and overlong words get a friendly message, and
// PersonSearch is not asked.
func (h *handler) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	data := searchData{Query: q}
	switch {
	case q == "":
		data.Empty = true
	default:
		found, err := h.core.PersonSearch(store.SearchQuery{Text: q})
		if err != nil {
			if errors.Is(err, core.ErrInvalid) {
				data.TooLong = true
				break
			}
			h.failed(w, r, err)
			return
		}
		data.Asked = true
		data.Partial = found.Partial
		for _, hit := range found.Hits {
			data.Hits = append(data.Hits, searchHit{Path: hit.Path, Title: hit.Title, Snippet: hit.Snippet, Replaced: found.Replaced[hit.ID]})
		}
		if found.ByMeaning != nil {
			data.MeaningOn = true
			for _, hit := range found.ByMeaning {
				data.ByMeaning = append(data.ByMeaning, meaningHit{
					Path: hit.Path, Title: hit.Title, Heading: hit.Heading, Snippet: hit.Snippet,
					Similarity: hit.Similarity, Replaced: found.Replaced[hit.ID],
				})
			}
			if found.MeaningNote != nil {
				data.MeaningNote = h.text.Error(found.MeaningNote)
			}
			data.MeaningFailed = found.MeaningFailed
		}
	}
	h.showView(w, r, http.StatusOK, "search", view{
		Lang: h.text.Lang(), Title: h.text.T("web_search_title"), LoggedIn: true, Query: q, Data: data,
	})
}

// highlight shows a search snippet's matches as <mark>. The search marks each
// match with "**", for agents; here every bit of text is escaped and only
// those marks become HTML. A "**" with no partner after it stays as it is. A
// page's own "**bold**" is marked too: it cannot be told from a match.
func highlight(snippet string) template.HTML {
	parts := strings.Split(snippet, "**")
	var b strings.Builder
	for i, part := range parts {
		text := template.HTMLEscapeString(part)
		switch {
		case i%2 == 0:
			b.WriteString(text)
		case i == len(parts)-1:
			b.WriteString("**" + text)
		default:
			b.WriteString("<mark>" + text + "</mark>")
		}
	}
	return template.HTML(b.String())
}

// csrfToken is the form token for this session. Another site cannot read it:
// the page is same-origin, and the cookie is HttpOnly.
func csrfToken(session string) string {
	sum := sha256.Sum256([]byte("fipni-web-dismiss\x00" + session))
	return hex.EncodeToString(sum[:])
}

func csrfOK(session, got string) bool {
	want := csrfToken(session)
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// sameSitePost refuses a POST that another site made. Browsers send Origin on
// POST, and Sec-Fetch-Site when they have it. Both missing is refused too.
// "Origin: null" is a browser hiding where a form is from (a page served with
// "no-referrer", from before this one); then only the browser's own
// Sec-Fetch-Site, which no page can set, may say it is this site.
func sameSitePost(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "null" {
		return site == "same-origin"
	}
	if origin == "" {
		return site == "same-origin" || site == "none"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.Host != r.Host {
		return false
	}
	if r.TLS != nil {
		return u.Scheme == "https"
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

type meterData struct {
	Days   int
	Rows   []store.MeterDay
	Totals []store.MeterDay // one per agent, Day empty
}

func (h *handler) meter(w http.ResponseWriter, r *http.Request) {
	rows, err := h.core.PersonMeter(MeterDays)
	if err != nil {
		h.failed(w, r, err)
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
	h.show(w, r, http.StatusOK, "meter", h.text.T("web_meter_title"), true, data)
}

// theme remembers a light or dark look for this browser. Only the person's
// session may do it, and only by POST from this site, with the session's CSRF
// token. Viewing stays read-only.
func (h *handler) theme(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		h.message(w, r, http.StatusMethodNotAllowed, "web_read_only", owner)
		return
	}
	if !owner {
		h.message(w, r, http.StatusUnauthorized, "web_login_needed", false)
		return
	}
	if !sameSitePost(r) {
		h.message(w, r, http.StatusForbidden, "web_theme_refused", true)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "web_theme_refused", true)
		return
	}
	if !csrfOK(session, r.PostForm.Get("csrf")) {
		h.message(w, r, http.StatusForbidden, "web_theme_refused", true)
		return
	}
	to := r.PostForm.Get("to")
	if to != "light" && to != "dark" {
		h.message(w, r, http.StatusBadRequest, "web_theme_refused", true)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: ThemeCookie, Value: to, Path: "/",
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   365 * 24 * 60 * 60,
	})
	http.Redirect(w, r, safeNext(r.PostForm.Get("next")), http.StatusSeeOther)
}

func chosenTheme(r *http.Request) string {
	cookie, err := r.Cookie(ThemeCookie)
	if err != nil {
		return ""
	}
	if cookie.Value == "light" || cookie.Value == "dark" {
		return cookie.Value
	}
	return ""
}

// safeNext is a local path to send the browser back to. Anything that is not
// a path on this site, such as //elsewhere or a full URL, becomes the web
// page's home. So does an address that only takes a POST, such as the page
// that says a Log out was refused: going back there would be "not allowed".
// Dismiss goes back to the health page.
func safeNext(next string) string {
	if next == "" || strings.ContainsAny(next, "\\\x00\r\n") {
		return Prefix
	}
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return Prefix
	}
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" || u.Scheme != "" || u.Opaque != "" || u.User != nil {
		return Prefix
	}
	if u.Path == "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") {
		return Prefix
	}
	switch path.Clean(u.Path) {
	case dismissPath:
		return healthPath
	case themePath, logoutPath:
		return Prefix
	}
	out := u.EscapedPath()
	if u.RawQuery != "" {
		out += "?" + u.Query().Encode()
	}
	if !strings.HasPrefix(out, "/") || strings.HasPrefix(out, "//") {
		return Prefix
	}
	return out
}

func parentFolder(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

// folder is the folder the place is in, or is.
func (at place) folder() string {
	if at.Page != "" {
		return parentFolder(at.Page)
	}
	return at.Folder
}

// crumbs are the breadcrumbs for a place: Home, each folder down to it, then
// the page, and what of the page is shown. A page with no place, such as the
// health page, gets Home and its title.
func (h *handler) crumbs(at place, title string) []crumb {
	out := []crumb{{Name: h.text.T("web_nav_home"), Href: Prefix}}
	if folder := at.folder(); folder != "" {
		parts := strings.Split(folder, "/")
		for i := range parts {
			p := strings.Join(parts[:i+1], "/")
			out = append(out, crumb{Name: parts[i], Href: browsePath + links.EscapePath(p), Here: at.Page == "" && i == len(parts)-1})
		}
	}
	switch {
	case at.Page != "":
		out = append(out, crumb{Name: cmp.Or(at.PageTitle, path.Base(at.Page)), Href: pagePath + links.EscapePath(at.Page), Here: at.Inside == ""})
		if at.Inside != "" {
			out = append(out, crumb{Name: at.Inside, Here: true})
		}
	case at.Folder != "":
	case at.Home || title == "":
		out[0].Here = true
	default:
		out = append(out, crumb{Name: title, Here: true})
	}
	return out
}

func buildNav(pages []store.Record, hereFolder, herePage string) navFolder {
	root := navFolder{Open: true}
	for _, p := range pages {
		insertPage(&root, p)
	}
	sortNav(&root)
	markOpen(&root, hereFolder, herePage)
	return root
}

func insertPage(folder *navFolder, p store.Record) {
	dir := parentFolder(p.Path)
	if dir == folder.Path {
		folder.Pages = append(folder.Pages, navPage{Title: p.Title, Path: p.Path})
		return
	}
	rest := strings.TrimPrefix(dir, folder.Path)
	rest = strings.TrimPrefix(rest, "/")
	child, _, _ := strings.Cut(rest, "/")
	childPath := child
	if folder.Path != "" {
		childPath = folder.Path + "/" + child
	}
	for i := range folder.Folders {
		if folder.Folders[i].Path == childPath {
			insertPage(&folder.Folders[i], p)
			return
		}
	}
	folder.Folders = append(folder.Folders, navFolder{Name: child, Path: childPath})
	insertPage(&folder.Folders[len(folder.Folders)-1], p)
}

func sortNav(folder *navFolder) {
	slices.SortFunc(folder.Folders, func(a, b navFolder) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(folder.Pages, func(a, b navPage) int { return strings.Compare(a.Title, b.Title) })
	for i := range folder.Folders {
		sortNav(&folder.Folders[i])
	}
}

func markOpen(folder *navFolder, hereFolder, herePage string) {
	here := herePage
	if here == "" {
		here = hereFolder
	}
	folder.Here = folder.Path != "" && folder.Path == hereFolder && herePage == ""
	folder.Open = folder.Path == "" || here == folder.Path || strings.HasPrefix(here, folder.Path+"/")
	for i := range folder.Pages {
		folder.Pages[i].Here = folder.Pages[i].Path == herePage
	}
	for i := range folder.Folders {
		markOpen(&folder.Folders[i], hereFolder, herePage)
	}
}
