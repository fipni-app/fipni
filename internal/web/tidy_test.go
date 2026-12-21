package web_test

import (
	"database/sql"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

const (
	tidyText = "The nightly backup runs at two and copies the data folder to the second disk every night.\n" +
		"If it fails, the health page shows the error the next morning, with what went wrong.\n" +
		"To run it again by hand, stop the timer, run the backup command, and check the log afterwards."
	tidyFact = "The nightly backup keeps fourteen copies and removes older ones only after a new one is checked."
)

// tidyPages writes one warning of each kind. Titles and the to-do's title
// hold HTML, as an agent could write: the page must show it as text.
func tidyPages(s *site) {
	s.t.Helper()
	s.create("alice", core.NewPage{Path: "backup/restart", Title: "Restart", Content: tidyText})
	s.create("alice", core.NewPage{Path: "notes/copy", Title: "Restart <i>copy</i>", Content: tidyText + "\nOne more line about the second disk."})
	s.create("alice", core.NewPage{Path: "disks", Title: "Disks", Content: "The second disk was replaced in November.\n" + tidyFact +
		"\nSee [it](/backup/restart).", Sources: []store.Source{{From: "the <b>manual</b>", Checked: "2020-01-01"}}})
	s.create("alice", core.NewPage{Path: "checklist", Title: "Checklist", Content: "Update the system on Sundays and reboot if the kernel changed.\n" + tidyFact})
	todo, err := s.service.AddTodo("alice", core.NewTodo{Title: "Old <script>work</script>"})
	if err != nil {
		s.t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(s.dir, "fipni.db"))
	if err != nil {
		s.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE todos SET updated = ? WHERE id = ?", time.Now().AddDate(0, 0, -40).UnixNano(), todo.ID); err != nil {
		s.t.Fatal(err)
	}
}

// The health page's tidy-up section (M12): every kind with its code, so the
// person can dismiss it with fipni tidy dismiss; what agents wrote shown as
// text; the person's settings; and still nothing to click that changes
// anything.
func TestTheHealthPageTidyUp(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.TodoStaleDays = 20 })
	session := s.login()
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{
		"<h2>Tidy-up check</h2>", "The check itself changes nothing.", "A page replaced as a whole is in none of them.", "run fipni tidy dismiss CODE on this computer",
		"None: another page links to every page.", "None: no two pages have 0.5 or more of their 3-word runs in common.",
		"None unchanged for more than 20 days.", "None checked more than 180 days ago.", "<h3>Facts written twice</h3>\n<p class=\"good\">None found.</p>",
		"<h3>Lines on 5 or more pages</h3>\n<p class=\"good\">None found.</p>",
	}, "Dismissed, and still hidden", "The AI helper is on")

	tidyPages(s)
	report, err := s.service.PersonHealth(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	r := report.Tidy
	if r.OrphansTotal != 3 || len(r.NearCopies) != 1 || len(r.StaleTodos) != 1 || len(r.OldSources) != 1 || len(r.FactsTwice) != 1 {
		t.Fatalf("not one of each kind: %+v", r)
	}
	near := r.NearCopies[0].Code()
	wants := []string{
		"No other page links to these. A folder with 10 or more orphans, at least half its pages (its subfolders&#39; counted too), is one row, first; then the pages alone, least recently changed first:",
		`<td class="path">` + core.OrphanCode(r.Orphans[0]),
		"Pairs of pages that are near copies, closest first.",
		`<td class="path">` + near,
		`<a href="/web/page/backup/restart">Restart</a> <span class="path">backup/restart</span></td>` +
			`<td><a href="/web/page/notes/copy">Restart &lt;i&gt;copy&lt;/i&gt;</a> <span class="path">notes/copy</span></td><td class="num">0.817</td><td class="num">-</td></tr>`,
		"Unfinished to-dos (open, or taken by an agent) with no change for more than 20 days, oldest first:",
		`<td class="path">` + r.StaleTodos[0].Code(),
		`#1 Old &lt;script&gt;work&lt;/script&gt;</td><td>open</td><td class="num">40</td></tr>`,
		"Sources last checked more than 180 days ago:",
		`<td class="path">` + r.OldSources[0].Code(),
		`<a href="/web/page/disks">Disks</a></td><td>the &lt;b&gt;manual&lt;/b&gt;</td><td>2020-01-01</td>`,
		"Sentences on 2 to 4 pages that are the same, or nearly (0.7 or more of their words in common): one row for each fact",
		`<td class="path">` + r.FactsTwice[0].Code(),
		`<a href="/web/page/checklist">Checklist</a> <span class="path">checklist</span><br>` +
			`<a href="/web/page/disks">Disks</a> <span class="path">disks</span></td><td><q>` + tidyFact + `</q></td><td class="num">1.000</td></tr>`,
		`action="/web/health/dismiss"`, ">Dismiss</button>",
	}
	body(t, s.get("GET", "/web/health", session), http.StatusOK, wants,
		"<i>copy</i>", "<script>", "<b>manual</b>", "Dismissed, and still hidden")

	// Dismissed by the person's command: gone from the page, and counted.
	if _, err := core.DismissTidy(s.store.Access, s.dir, config.Default(), []string{near}, time.Now()); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{
		"Dismissed, and still hidden: 1. The lists below leave them out; fipni tidy undismiss CODE shows one again.",
		"None: no two pages have 0.5 or more of their 3-word runs in common.",
	}, near)

	es := newSiteWith(t, "es", nil)
	tidyPages(es)
	body(t, es.get("GET", "/web/health", es.login()), http.StatusOK, []string{
		"<h2>Comprobación de limpieza</h2>", "La comprobación en sí no cambia nada.", "Una página sustituida entera no está en ninguna.", "ejecuta fipni tidy dismiss CÓDIGO", ">Descartar</button>",
		"<h3>Páginas huérfanas</h3>", "<h3>Casi copias</h3>", "<th>Palabras en común</th><th>Por el significado</th>",
		"<h3>Tareas paradas</h3>", "sin cambios desde hace más de 30 días", "<td>abierta</td>",
		"<h3>Fuentes antiguas</h3>", "<h3>Datos escritos dos veces</h3>", "<th>Código</th>", "<h3>Líneas en 5 páginas o más</h3>",
	})
}

// A line on 5 or more pages is one row of its own table, with how many pages,
// the first 3 of them, and its wording as text; a fact in two wordings
// shows both.
func TestTheHealthPageBoilerplate(t *testing.T) {
	s := newSite(t)
	banner := "This page was brought in from the old wiki & may be out of date, so check it."
	drained := "The garden hose must be drained before the first frost or the pipe will crack."
	for i := range 6 {
		var own []string
		for k := range 30 {
			own = append(own, fmt.Sprintf("p%dw%d", i, k))
		}
		content := strings.Join(own, " ") + ".\n\n" + banner
		if i < 2 {
			content += "\n\n" + drained
		} else if i == 2 {
			content += "\n\n" + strings.Replace(drained, "drained", "emptied", 1)
		}
		s.create("alice", core.NewPage{Path: fmt.Sprintf("import/%d", i), Title: fmt.Sprintf("Page %d", i), Content: content})
	}
	report, err := s.service.PersonHealth(time.Now())
	if err != nil || report.Tidy.BoilerplateTotal != 1 || report.Tidy.FactsTwiceTotal != 1 {
		t.Fatalf("%+v %v", report.Tidy, err)
	}
	body(t, s.get("GET", "/web/health", s.login()), http.StatusOK, []string{
		"<h3>Lines on 5 or more pages</h3>",
		"Sentences on 5 pages or more, the same or nearly: most likely boilerplate",
		`<td class="path">` + report.Tidy.Boilerplate[0].Code(),
		`<td class="num">6</td><td><a href="/web/page/import/0">Page 0</a> <span class="path">import/0</span><br>` +
			`<a href="/web/page/import/1">Page 1</a> <span class="path">import/1</span><br><a href="/web/page/import/2">Page 2</a> <span class="path">import/2</span></td>` +
			`<td><q>This page was brought in from the old wiki &amp; may be out of date, so check it.</q></td></tr>`,
		`<td><q>` + drained + `</q><br><q>` + strings.Replace(drained, "drained", "emptied", 1) + `</q></td><td class="num">0.857</td></tr>`,
	}, "wiki & may")
}

// A folder where most pages are orphans is one row, first, with 3 of its
// pages linked; its pages are not rows of their own.
func TestTheHealthPageOrphanFolder(t *testing.T) {
	s := newSite(t)
	for i := range 12 {
		if _, err := s.store.Create(fmt.Sprintf("import/%02d", i), fmt.Sprintf("Old <i>%d</i>", i), "Alone.", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	report, err := s.service.PersonHealth(time.Now())
	if err != nil || len(report.Tidy.OrphanFolders) != 1 {
		t.Fatalf("%+v %v", report.Tidy.OrphanFolders, err)
	}
	body(t, s.get("GET", "/web/health", s.login()), http.StatusOK, []string{
		"A folder with 10 or more orphans, at least half its pages",
		`<td class="path">` + report.Tidy.OrphanFolders[0].Code(),
		`Folder import/: 12 of its 12 pages are orphans, such as ` +
			`<a href="/web/page/import/00">Old &lt;i&gt;0&lt;/i&gt;</a> <span class="path">import/00</span>, ` +
			`<a href="/web/page/import/01">Old &lt;i&gt;1&lt;/i&gt;</a> <span class="path">import/01</span>, ` +
			`<a href="/web/page/import/02">Old &lt;i&gt;2&lt;/i&gt;</a> <span class="path">import/02</span></td><td>-</td></tr>`,
	}, "import/03<", "<i>0</i>", "Not shown")
}

// Past 50, a list says how many are not shown.
func TestTheHealthPageTidyUpSaysHowManyMore(t *testing.T) {
	s := newSite(t)
	for i := range 53 {
		if _, err := s.store.Create(fmt.Sprintf("many-%02d", i), "T", fmt.Sprintf("Page %d.", i), nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	body(t, s.get("GET", "/web/health", s.login()), http.StatusOK, []string{"Not shown: 3 more. fipni tidy --all lists them all."}, "many-52<")
}

// M14 step 5: the health page lists missing quotes, as text, with their codes.
func TestTheHealthPageMissingQuotes(t *testing.T) {
	s := newSiteWith(t, "en", func(*config.Config) {})
	session := s.login()
	const none = `<p class="good">No outstanding missing-quote warnings. Quotes from anywhere but a Fipni page are not checked.</p>`
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{
		"<h3>Missing quotes</h3>\n" + none}, "they name:")
	s.create("alice", core.NewPage{Path: "times", Title: "Times", Content: "The backup runs at 03:00."})
	s.create("alice", core.NewPage{Path: "gone", Title: "Gone", Content: "It was here."})
	var list []store.Source
	for i := range 18 {
		list = append(list, store.Source{From: "/times", Quote: fmt.Sprintf("made up %d", i)})
	}
	s.create("alice", core.NewPage{Path: "a", Title: "First <i>one</i>", Content: "x",
		Sources: append([]store.Source{{From: "/times", Quote: "<b>02:00</b>"}, {From: "/gone", Quote: "It was here."}}, list...)})
	s.create("alice", core.NewPage{Path: "b", Title: "B", Content: "x", Sources: list})
	s.create("alice", core.NewPage{Path: "c", Title: "C", Content: "x", Sources: list})
	if _, err := s.service.Delete("alice", "gone", 1); err != nil {
		t.Fatal(err)
	}
	r, err := s.service.PersonTidy(time.Now())
	if err != nil || r.MissingQuotesTotal != 56 {
		t.Fatalf("%d missing quotes, %v", r.MissingQuotesTotal, err)
	}
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{
		"Quotes that are not, or no longer, on the Fipni page their source names:",
		`<td class="path">` + r.MissingQuotes[0].Code(),
		`<a href="/web/page/a">First &lt;i&gt;one&lt;/i&gt;</a></td><td>/times</td><td><q>&lt;b&gt;02:00&lt;/b&gt;</q></td></tr>`,
		`<td>/gone (in the trash)</td><td><q>It was here.</q></td></tr>`,
		"Not shown: 6 more. fipni tidy --all lists them all.",
	}, "<b>02:00", none)

	// With every warning dismissed, the page does not say that the quotes are
	// there: they are not.
	for r.MissingQuotesTotal > 0 { // 50 at a time
		var codes []string
		for _, q := range r.MissingQuotes {
			codes = append(codes, q.Code())
		}
		if _, err := core.DismissTidy(s.store.Access, s.dir, config.Default(), codes, time.Now()); err != nil {
			t.Fatal(err)
		}
		if r, err = s.service.PersonTidy(time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{"<h3>Missing quotes</h3>\n" + none}, "they name:", "is on that page")
}

var csrfField = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

func healthCSRF(t *testing.T, page string) string {
	t.Helper()
	m := csrfField.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no CSRF token on the health page:\n%s", page)
	}
	return m[1]
}

func (s *site) postDismiss(session, form string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest("POST", "/web/health/dismiss", strings.NewReader(form))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Host = "example.com"
	r.Header.Set("Origin", "http://example.com")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if session != "" {
		r.AddCookie(&http.Cookie{Name: "fipni_web", Value: session})
	}
	for _, c := range change {
		c(r)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

// The owner sees Dismiss on the health page and can hide a warning; it is
// gone on reload. A session that is not the owner's does not see the button
// and cannot dismiss. A missing or wrong CSRF check is refused.
func TestTheHealthPageDismissesAWarning(t *testing.T) {
	s := newSite(t)
	tidyPages(s)
	session := s.login()
	report, err := s.service.PersonHealth(time.Now())
	if err != nil || len(report.Tidy.NearCopies) != 1 {
		t.Fatalf("near copies: %+v %v", report.Tidy.NearCopies, err)
	}
	near := report.Tidy.NearCopies[0]
	page := s.get("GET", "/web/health", session).Body.String()
	if !strings.Contains(page, ">Dismiss</button>") || !strings.Contains(page, near.Code()) {
		t.Fatalf("the owner does not see Dismiss:\n%s", page)
	}
	csrf := healthCSRF(t, page)
	form := url.Values{"csrf": {csrf}, "code": {near.Code()}, "kind": {near.Kind()}, "target": {near.About()}}.Encode()

	w := s.postDismiss(session, form)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/web/health" {
		t.Fatalf("dismiss: %d %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{
		"Dismissed, and still hidden: 1.",
		"None: no two pages have 0.5 or more of their 3-word runs in common.",
	}, near.Code())

	// GET never dismisses.
	if w := s.get("GET", "/web/health/dismiss", session); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET dismiss: %d", w.Code)
	}
}

func TestTheHealthPageDismissRejectsNonOwnerAndBadCSRF(t *testing.T) {
	s := newSite(t)
	tidyPages(s)
	session := s.login()
	report, err := s.service.PersonHealth(time.Now())
	if err != nil || len(report.Tidy.NearCopies) != 1 {
		t.Fatalf("near copies: %+v %v", report.Tidy.NearCopies, err)
	}
	near := report.Tidy.NearCopies[0]
	page := s.get("GET", "/web/health", session).Body.String()
	csrf := healthCSRF(t, page)
	form := url.Values{"csrf": {csrf}, "code": {near.Code()}, "kind": {near.Kind()}, "target": {near.About()}}.Encode()

	// Not signed in: the health page is not shown, and POST is refused.
	body(t, s.get("GET", "/web/health", ""), http.StatusUnauthorized, []string{"Log in first"}, "Dismiss", near.Code())
	want(t, s.postDismiss("", form), http.StatusUnauthorized, "Log in first")
	want(t, s.postDismiss("fipni_session_"+strings.Repeat("0", 64), form), http.StatusUnauthorized, "Log in first")
	withKey := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.key) }
	want(t, s.postDismiss("", form, withKey), http.StatusUnauthorized, "Log in first")

	still, err := s.service.PersonTidy(time.Now())
	if err != nil || still.NearCopiesTotal != 1 {
		t.Fatalf("a refused dismiss hid the warning: %+v %v", still.NearCopies, err)
	}

	// Missing or bad CSRF, or a POST from another site.
	want(t, s.postDismiss(session, url.Values{"code": {near.Code()}, "kind": {near.Kind()}, "target": {near.About()}}.Encode()),
		http.StatusForbidden, "was not dismissed")
	want(t, s.postDismiss(session, url.Values{"csrf": {"00"}, "code": {near.Code()}, "kind": {near.Kind()}, "target": {near.About()}}.Encode()),
		http.StatusForbidden, "was not dismissed")
	want(t, s.postDismiss(session, form, func(r *http.Request) {
		r.Header.Set("Origin", "http://evil.example")
	}), http.StatusForbidden, "was not dismissed")
	want(t, s.postDismiss(session, form, func(r *http.Request) {
		r.Header.Del("Origin")
		r.Header.Del("Sec-Fetch-Site")
	}), http.StatusForbidden, "was not dismissed")
	want(t, s.postDismiss(session, form, func(r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}), http.StatusForbidden, "was not dismissed")

	// Kind and target must match the warning the code names now.
	want(t, s.postDismiss(session, url.Values{"csrf": {csrf}, "code": {near.Code()}, "kind": {"orphan"}, "target": {near.About()}}.Encode()),
		http.StatusBadRequest, "was not dismissed")
	want(t, s.postDismiss(session, url.Values{"csrf": {csrf}, "code": {near.Code()}, "kind": {near.Kind()}, "target": {"somewhere else"}}.Encode()),
		http.StatusBadRequest, "was not dismissed")

	still, err = s.service.PersonTidy(time.Now())
	if err != nil || still.NearCopiesTotal != 1 {
		t.Fatalf("a refused dismiss hid the warning: %+v %v", still.NearCopies, err)
	}
}

// The longest warning there can be, a fact written twice on 4 pages whose
// paths are each 800 bytes of "ñ", can be dismissed: its form is about 10 KB
// as a browser sends it, more than the 4 KB that was once the limit.
func TestDismissTakesTheLongestTarget(t *testing.T) {
	s := newSite(t)
	segment := strings.Repeat("ñ", 50) // 100 bytes, the most a part may have
	long := strings.Repeat(segment+"/", 7)
	for i, letter := range []string{"a", "b", "c", "d"} {
		var own []string
		for j := range 60 {
			own = append(own, fmt.Sprintf("w%dx%d", i, j))
		}
		p := long + strings.Repeat("ñ", 46) + letter // 800 bytes
		if len(p) != 800 {
			t.Fatalf("path of %d bytes", len(p))
		}
		s.create("alice", core.NewPage{Path: p, Title: letter, Content: strings.Join(own, " ") + ".\n" + tidyFact})
	}
	session := s.login()
	page := s.get("GET", "/web/health", session).Body.String()
	m := regexp.MustCompile(`name="code" value="(f-[0-9a-f]{8})"><input type="hidden" name="kind" value="fact_twice"><input type="hidden" name="target" value="([^"]*)">`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no fact written twice to dismiss:\n%s", page)
	}
	form := url.Values{"csrf": {healthCSRF(t, page)}, "code": {m[1]}, "kind": {"fact_twice"}, "target": {html.UnescapeString(m[2])}}.Encode()
	if len(form) < 9<<10 {
		t.Fatalf("the form is only %d bytes", len(form))
	}
	if w := s.postDismiss(session, form); w.Code != http.StatusSeeOther {
		t.Fatalf("a %d-byte dismiss: %d %s", len(form), w.Code, w.Body)
	}
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{"Dismissed, and still hidden: 1."}, m[1])
}
