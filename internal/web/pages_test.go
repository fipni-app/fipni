package web_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

func (s *site) create(who string, p core.NewPage) core.Result {
	s.t.Helper()
	r, err := s.service.Create(who, p)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

// body checks a page's status and that it holds every want and none of the
// refuse.
func body(t *testing.T, w interface {
	Result() *http.Response
}, status int, wants []string, refuse ...string) {
	t.Helper()
	r := w.Result()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := r.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	got := b.String()
	if r.StatusCode != status {
		t.Errorf("status %d, want %d:\n%s", r.StatusCode, status, got)
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range refuse {
		if strings.Contains(got, bad) {
			t.Errorf("should not hold %q:\n%s", bad, got)
		}
	}
}

// The M9 promise for reading (open question 30): the person browses folders
// and reads pages, shown as formatted text; links between pages stay inside
// the web page; HTML or scripts written in a page never run.
func TestThePersonBrowsesAndReadsPages(t *testing.T) {
	s := newSite(t)
	session := s.login()
	plan := s.create("alice", core.NewPage{Path: "garden/plan", Title: "Plan <b>bold</b>", Tags: []string{"plants"},
		Sources: []store.Source{{From: "the owner said so in chat", Checked: "2026-11-30"}},
		Content: "## When\n\nSee [watering](/garden/watering#when) and [the site](https://example.org).\n\n" +
			"<script>alert('page')</script>\n\n[click](javascript:alert('link'))\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"})
	s.create("bob", core.NewPage{Path: "garden/watering", Title: "Watering", Content: "## When\n\nFridays."})
	s.create("alice", core.NewPage{Path: "top-note", Title: "A note at the top", Content: "x"})

	body(t, s.get("GET", "/web/", session), http.StatusOK,
		[]string{`href="/web/browse/garden"`, "garden/", `href="/web/page/top-note"`, "A note at the top"})
	body(t, s.get("GET", "/web/browse/garden", session), http.StatusOK,
		[]string{`href="/web/page/garden/plan"`, `href="/web/page/garden/watering"`, "Watering", ">bob<", `href="/web/"`})

	body(t, s.get("GET", "/web/page/garden/plan", session), http.StatusOK, []string{
		"Plan &lt;b&gt;bold&lt;/b&gt;",                       // the title is text, not HTML
		`<h2 id="when">When</h2>`,                            // formatted, with a place to link to
		`href="/web/page/garden/watering#when"`,              // a page link stays in the web page
		`href="https://example.org"`,                         // other links are left as written
		"<table>", "the owner said so in chat", "2026-11-30", // GitHub's tables; the sources
		"Version 1, saved by alice", "Owner: alice.", "Tags:", `<span class="pill">plants</span>`,
		`href="/web/history/` + plan.ID + `"`,
	}, "<script", "javascript:", "<b>bold</b>")

	// A moved page is still found at its old path, and says so.
	if _, err := s.service.Move("bob", "garden/watering", 1, "garden/water"); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/page/garden/watering", session), http.StatusOK,
		[]string{"Fridays.", "garden/water", "This page moved: garden/watering is one of its old paths."})

	for _, url := range []string{"/web/page/nothing", "/web/page/.hidden", "/web/browse/nowhere", "/web/history/nothing",
		"/web/version/" + plan.ID + "/9", "/web/version/" + plan.ID + "/x", "/web/unknown"} {
		body(t, s.get("GET", url, session), http.StatusNotFound, []string{"There is nothing here."})
	}
	// Nothing is shown before logging in, not even "not found".
	for _, url := range []string{"/web/page/garden/plan", "/web/browse/garden", "/web/history/" + plan.ID, "/web/health", "/web/meter", "/web/unknown"} {
		body(t, s.get("GET", url, ""), http.StatusUnauthorized, []string{"Log in first"}, "Plan", "garden")
	}
	// The look is not private.
	if w := s.get("GET", "/web/style.css", ""); w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/css; charset=utf-8" {
		t.Errorf("style: %d %v", w.Code, w.Header())
	}
}

// Page history at the web page: who saved each version, when and why, and
// each earlier version readable (open question 27).
func TestThePersonReadsAPagesHistory(t *testing.T) {
	s := newSite(t)
	session := s.login()
	page := s.create("alice", core.NewPage{Path: "p", Title: "First title", Content: "one"})
	if _, err := s.service.Update("alice", "p", 1, store.Change{Content: str("two")}); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/history/"+page.ID, session), http.StatusOK, []string{
		`History of &#34;First title&#34;`, `href="/web/page/p"`,
		`href="/web/version/` + page.ID + `/1"`, `href="/web/version/` + page.ID + `/2"`,
		"alice: create", "alice: update",
	})
	body(t, s.get("GET", "/web/version/"+page.ID+"/1", session), http.StatusOK,
		[]string{"<p>one</p>", "This is version 1, an earlier one. The page is at version 2 now.", `href="/web/page/p"`}, "<p>two</p>")
	body(t, s.get("GET", "/web/version/"+page.ID+"/2", session), http.StatusOK, []string{"<p>two</p>"}, "an earlier one")

	// In the trash, its history is still there, with no link to a page.
	if _, err := s.service.Delete("alice", "p", 2); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/history/"+page.ID, session), http.StatusOK,
		[]string{"This page is in the trash.", "alice: delete"}, `href="/web/page/p"`)
	body(t, s.get("GET", "/web/version/"+page.ID+"/1", session), http.StatusOK, []string{"<p>one</p>", "an earlier one"}, `href="/web/page/p"`)
}

// A page whose saved copies are all gone from the data folder has no versions to
// show. Its history and each version are "not found", not a page cut off by an error.
func TestAPageWithNoSavedVersions(t *testing.T) {
	s := newSite(t)
	session := s.login()
	page := s.create("alice", core.NewPage{Path: "p", Title: "T", Content: "one"})
	if err := os.RemoveAll(filepath.Join(s.dir, "revisions", page.ID)); err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{"/web/history/" + page.ID, "/web/version/" + page.ID + "/1"} {
		body(t, s.get("GET", url, session), http.StatusNotFound, nil)
	}
}

func str(s string) *string { return &s }

// A page in a shared folder says so, with whom: the person sees who may edit
// it without asking. Other pages, and earlier versions, say nothing of it.
func TestAPageSaysItsFolderIsShared(t *testing.T) {
	s := newSite(t)
	session := s.login()
	page := s.create("alice", core.NewPage{Path: "games/one/rules", Title: "Rules", Content: "one"})
	s.create("alice", core.NewPage{Path: "games/one-old/rules", Title: "Old rules", Content: "x"})
	if _, err := s.service.Update("alice", "games/one/rules", 1, store.Change{Content: str("two")}); err != nil {
		t.Fatal(err)
	}
	const says, word = "In the folder games/one/, shared with alice, bob: their edits do not wait for you.", "shared with"
	body(t, s.get("GET", "/web/page/games/one/rules", session), http.StatusOK, []string{"<p>two</p>"}, word)
	for _, agent := range []string{"bob", "alice"} {
		if _, _, _, err := core.ShareFolder(s.store.Access, "games/one", agent); err != nil {
			t.Fatal(err)
		}
	}
	body(t, s.get("GET", "/web/page/games/one/rules", session), http.StatusOK, []string{says})
	body(t, s.get("GET", "/web/page/games/one-old/rules", session), http.StatusOK, []string{"Old rules"}, word)
	for _, n := range []string{"/1", "/2"} {
		body(t, s.get("GET", "/web/version/"+page.ID+n, session), http.StatusOK, []string{"Rules"}, word)
	}

	// A page moved out of the folder is not in it, also at its old path.
	if _, err := s.service.Move("alice", "games/one/rules", 2, "strict/rules"); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/page/games/one/rules", session), http.StatusOK, []string{"This page moved"}, word)
}

// The health page (open question 11 and M8's leftovers): the latest check,
// a failed backup next to the last good one, the broken links, every old
// source. And it says when nothing is recorded, rather than "all is well".
func TestTheHealthPage(t *testing.T) {
	s := newSite(t)
	session := s.login()
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{
		"No check recorded yet.", "A backup every 24h, keeping 14.", "No backup recorded yet.",
		"None: every link to a page leads to one.", "None checked more than 180 days ago.",
	})

	if _, err := s.store.Check(); err != nil {
		t.Fatal(err)
	}
	good := store.BackupResult{At: time.Now().Add(-48 * time.Hour), Kind: "auto", File: "/backups/good.zip"}
	bad := store.BackupResult{At: time.Now(), Kind: "auto", Error: "disk <full>"}
	for _, b := range []store.BackupResult{good, bad} {
		if err := s.store.RecordBackup(b); err != nil {
			t.Fatal(err)
		}
	}
	today := time.Now().Format("2006-01-02")
	// A link to an old path still leads to the moved page, so it is not
	// broken. (The page is written after the move: a move fixes the links
	// already there.)
	s.create("alice", core.NewPage{Path: "moved-from", Title: "M", Content: "x"})
	if _, err := s.service.Move("alice", "moved-from", 1, "moved-to"); err != nil {
		t.Fatal(err)
	}
	s.create("alice", core.NewPage{Path: "facts", Title: "Facts", Content: "See [gone](/gone), [here](/moved-from) and [facts](/facts).",
		Sources: []store.Source{{From: "an old book", Checked: "2020-01-01"}, {From: "today's check", Checked: today}, {From: "no date"}}})
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{
		"Passed on ",
		"The latest backup FAILED, on ", "disk &lt;full&gt;", "The latest good backup was made on ", "/backups/good.zip",
		"1 link(s) lead to no page:", `href="/web/page/facts"`, "/gone",
		"Sources last checked more than 180 days ago:", "an old book", "2020-01-01",
	}, "disk <full>", "/moved-from<", "today&#39;s check", "no date")
}

// The health page says how many lines the activity log has: every line, of
// every agent and of the person.
func TestTheHealthPageCountsTheLog(t *testing.T) {
	s := newSite(t)
	session := s.login()
	var before int
	page := s.get("GET", "/web/health", session).Body.String()
	if _, after, found := strings.Cut(page, "<h2>Activity log</h2>"); !found {
		t.Fatal("the health page says nothing of the activity log")
	} else if _, err := fmt.Sscanf(strings.TrimSpace(after), "<p>%d line(s) so far.</p>", &before); err != nil || before == 0 {
		t.Fatalf("%d lines, %v: %.80q", before, err, after)
	}
	for _, who := range []string{"alice", "bob", store.Person} {
		if err := s.store.Log(store.Entry{Agent: who, Action: "refused update"}); err != nil {
			t.Fatal(err)
		}
	}
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{fmt.Sprintf("<p>%d line(s) so far.</p>", before+3)})
}

// Backups turned off, and old sources measured by the person's setting.
func TestTheHealthPageFollowsTheSettings(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.BackupEvery = "off"; c.SourceMaxAgeDays = 1 })
	session := s.login()
	s.create("alice", core.NewPage{Path: "f", Title: "F", Content: "x",
		Sources: []store.Source{{From: "two days ago", Checked: time.Now().AddDate(0, 0, -2).Format("2006-01-02")}}})
	body(t, s.get("GET", "/web/health", session), http.StatusOK,
		[]string{"Scheduled backups are off", "more than 1 days ago:", "two days ago"}, "A backup every")
}

// The token meter page: per agent and per day, with tokens estimated at
// four characters each, rounded up.
func TestTheTokenMeterPage(t *testing.T) {
	s := newSite(t)
	session := s.login()
	body(t, s.get("GET", "/web/meter", session), http.StatusOK, []string{"Nothing counted yet.",
		"For an agent that uses MCP, these numbers also count what MCP itself sends"})
	for _, add := range []struct {
		agent   string
		in, out int64
	}{{"bob", 10, 30}, {"alice", 1, 2}, {"bob", 100, 300}} {
		if err := s.store.AddToMeter(add.agent, add.in, add.out); err != nil {
			t.Fatal(err)
		}
	}
	// Yesterday's count, written straight into the database: the totals add
	// up the days.
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	db, err := sql.Open("sqlite", filepath.Join(s.dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("INSERT INTO token_meter (agent, day, chars_in, chars_out) VALUES ('bob', ?, 1000, 3000)", yesterday)
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	today := time.Now().Format("2006-01-02")
	w := s.get("GET", "/web/meter", session)
	alice := `<tr><td>alice</td><td class="num">1</td><td class="num">2</td><td class="num">1</td></tr>`
	bob := `<tr><td>bob</td><td class="num">1110</td><td class="num">3330</td><td class="num">1110</td></tr>`
	page := w.Body.String()
	body(t, w, http.StatusOK, []string{
		"over the last 30 days", alice, bob,
		`<tr><td>` + today + `</td><td>bob</td><td class="num">110</td>`,
		`<tr><td>` + yesterday + `</td><td>bob</td><td class="num">1000</td>`,
	})
	if strings.Index(page, alice) > strings.Index(page, bob) {
		t.Error("the totals are not in name order")
	}
}

// The page speaks the person's language.
func TestTheWebPageInSpanish(t *testing.T) {
	s := newSiteWith(t, "es", nil)
	body(t, s.get("GET", "/web/", ""), http.StatusUnauthorized, []string{`lang="es"`, "Inicia sesión primero"})
	session := s.login()
	body(t, s.get("GET", "/web/", session), http.StatusOK, []string{"Todas las páginas", "Contador de tokens", "Todavía no hay páginas aquí."})
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{"La última comprobación", "Registro de actividad", "línea(s) hasta ahora.", "Enlaces rotos", "Fuentes antiguas"})
	body(t, s.get("GET", "/web/meter", session), http.StatusOK, []string{"Para un agente que usa MCP, estos números cuentan también"})
	s.create("alice", core.NewPage{Path: "juegos/uno", Title: "Uno", Content: "x"})
	if _, _, _, err := core.ShareFolder(s.store.Access, "juegos", "bob"); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/page/juegos/uno", session), http.StatusOK, []string{"En la carpeta juegos/, compartida con bob: sus ediciones no te esperan."})
}

// A page that was replaced says so, with the day and a link to the newer page,
// and leaves out what its mark does not say. An earlier version shows only its
// own text.
func TestAReplacedPageSaysSo(t *testing.T) {
	const on, undated, newer = "This page no longer holds: it was replaced on 2026-01-05.", "This page no longer holds: it was replaced.", "The newer page:"
	s := newSite(t)
	session := s.login()
	s.create("alice", core.NewPage{Path: "a/new", Title: "New", Content: "x"})
	old := s.create("alice", core.NewPage{Path: "old", Title: "Old", Content: "**Replaced 2026-01-05:** [new](/a/new)"})
	s.create("alice", core.NewPage{Path: "bad", Title: "Bad", Content: "**Replaced 2026-01-05**"})
	s.create("alice", core.NewPage{Path: "worse", Title: "Worse", Content: "**Replaced soon:** [new](/a/new)"})
	body(t, s.get("GET", "/web/page/old", session), http.StatusOK, []string{on, newer + ` <a href="/web/page/a/new">a/new</a>`}, undated)
	body(t, s.get("GET", "/web/page/bad", session), http.StatusOK, []string{on}, newer)
	body(t, s.get("GET", "/web/page/worse", session), http.StatusOK, []string{undated, newer}, "replaced on")
	body(t, s.get("GET", "/web/page/a/new", session), http.StatusOK, nil, "no longer holds", newer)
	body(t, s.get("GET", "/web/version/"+old.ID+"/1", session), http.StatusOK, nil, "no longer holds", newer)

	es := newSiteWith(t, "es", nil)
	es.create("alice", core.NewPage{Path: "nueva", Title: "N", Content: "x"})
	es.create("alice", core.NewPage{Path: "vieja", Title: "V", Content: "**Sustituida el 2026-01-05:** [nueva](/nueva)"})
	body(t, es.get("GET", "/web/page/vieja", es.login()), http.StatusOK,
		[]string{"Esta página ya no vale: se sustituyó el 2026-01-05.", `La página más nueva: <a href="/web/page/nueva">nueva</a>`})
}

// A source's quote shows under it, as text and never as HTML (M14).
func TestAQuoteShowsOnThePage(t *testing.T) {
	s := newSite(t)
	s.create("alice", core.NewPage{Path: "p", Title: "T", Content: "x", Sources: []store.Source{
		{From: "a book", Checked: "2026-12-01", Quote: "It runs <b>daily</b> & at 03:00."}, {From: "no words"}}})
	body(t, s.get("GET", "/web/page/p", s.login()), http.StatusOK,
		[]string{`</span><br><q>It runs &lt;b&gt;daily&lt;/b&gt; &amp; at 03:00.</q></li>`, `<li>no words</li>`}, "<b>daily")
}
