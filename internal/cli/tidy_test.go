package cli

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

const (
	tidyText = "The nightly backup runs at two and copies the data folder to the second disk every night.\n" +
		"If it fails, the health page shows the error the next morning, with what went wrong.\n" +
		"To run it again by hand, stop the timer, run the backup command, and check the log afterwards."
	// The fact written twice holds a terminal control sequence, as an
	// agent's page text could (titles and sources refuse them).
	tidyFact = "The nightly backup keeps fourteen copies \x1b[2Jand removes older ones only after a new one is checked."
)

// tidyPages makes one warning of each kind, while the server's store stays
// open: "fipni tidy" must work beside it.
func tidyPages(t *testing.T, in install) {
	t.Helper()
	for _, p := range []core.NewPage{
		{Path: "backup/restart", Title: "Restart", Content: tidyText},
		{Path: "notes/copy", Title: "Restart", Content: tidyText + "\nOne more line about the second disk."},
		{Path: "disks", Title: "Disks", Content: "The second disk was replaced in November.\n" + tidyFact + "\nSee [it](/backup/restart).",
			Sources: []store.Source{{From: "the manual", Checked: "2020-01-01"}}},
		{Path: "checklist", Title: "Checklist", Content: "Update the system on Sundays and reboot if the kernel changed.\n" + tidyFact},
	} {
		if _, err := in.service.Create("alice", p); err != nil {
			t.Fatal(err)
		}
	}
	todo, err := in.service.AddTodo("alice", core.NewTodo{Title: "Old \"work\""})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(in.dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE todos SET updated = ? WHERE id = ?", time.Now().AddDate(0, 0, -40).UnixNano(), todo.ID); err != nil {
		t.Fatal(err)
	}
}

var tidyCode = regexp.MustCompile(`[ontsqfb]-[0-9a-f]{8}`)

// fipni tidy lists every kind with its code, in English and Spanish, and
// prints what agents wrote quoted, so it cannot steer the terminal.
func TestTidyCommand(t *testing.T) {
	in := newInstall(t)
	// The person's setting, which the command reads from config.json.
	if err := os.WriteFile(filepath.Join(in.dir, config.FileName), []byte(`{"todo_stale_days": 20}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tidyPages(t, in)
	code, out, errs := in.fipni("en", "tidy")
	if code != exitOK || errs != "" {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "tidy", out, "The tidy-up check. It only reports: nothing was changed.\n",
		"Orphan pages, which no other page links to (3), least recently changed first:\n",
		`"notes/copy"  (changed `,
		"Near copies (1), closest first:\n",
		`"backup/restart" and "notes/copy"  (0.893 of their 3-word runs in common)`,
		"Stale to-dos, unfinished with no change for more than 20 days (1), oldest first:\n",
		`#1 "Old \"work\""  (open, 40 days)`,
		"Old sources, checked more than 180 days ago (1), oldest first:\n",
		`"disks": "the manual"  (checked 2020-01-01, `,
		"Facts written twice, on 2 to 4 pages (1), closest first:\n",
		`  on 2 pages, "checklist" and "disks"; the same words:`+"\n      "+fmt.Sprintf("%q", tidyFact)+"\n\n",
		"Lines on 5 or more pages, likely boilerplate (0), most pages first:\n",
		`copies \x1b[2Jand removes`,
		"To hide a warning you have checked and is fine: fipni tidy dismiss CODE.")
	if strings.Contains(out, "\x1b") || strings.Contains(out, "Dismissed, and still hidden") || strings.Contains(out, "AI helper") {
		t.Errorf("a raw control character, a dismissed count or the helper:\n%q", out)
	}
	if n := len(tidyCode.FindAllString(out, -1)); n != 7 {
		t.Errorf("%d codes for 7 warnings:\n%s", n, out)
	}

	_, out, _ = in.fipni("es", "tidy")
	contains(t, "Spanish", out, "La comprobación de limpieza. Solo informa: no se ha cambiado nada.",
		"Páginas huérfanas, a las que no enlaza ninguna otra página (3)", "Casi copias (1)",
		"Tareas paradas, sin terminar y sin cambios desde hace más de 20 días (1)", "(abierta, 40 días)",
		"Fuentes antiguas, comprobadas hace más de 180 días (1)", "Datos escritos dos veces, en 2 a 4 páginas (1)",
		`en 2 páginas, "checklist" y "disks"; las mismas palabras:`, "Líneas en 5 páginas o más, probablemente texto repetido (0)",
		"fipni tidy dismiss CÓDIGO")
}

// A line on 5 or more pages is listed once, as likely boilerplate, with 3 of
// its pages and how many in all; a fact on 3 pages in 2 wordings names all 3
// and shows both. Dismissed, a line says it stays hidden until undismissed.
// What agents wrote is quoted.
func TestTidyCommandBoilerplate(t *testing.T) {
	in := newInstall(t)
	banner := "This page was brought in from the old wiki \x1b[2Jand may be out of date, so check it."
	drained := "The garden hose must be drained before the first frost or the pipe will crack."
	for i := range 6 {
		var own []string
		for k := range 30 {
			own = append(own, fmt.Sprintf("p%dw%d", i, k))
		}
		content := strings.Join(own, " ") + ".\n\n" + banner
		if i < 3 {
			content += "\n\n" + map[bool]string{true: drained, false: strings.Replace(drained, "drained", "emptied", 1)}[i < 2]
		}
		if _, err := in.service.Create("alice", core.NewPage{Path: fmt.Sprintf("import/%d", i), Title: "T", Content: content}); err != nil {
			t.Fatal(err)
		}
	}
	_, out, _ := in.fipni("en", "tidy")
	contains(t, "tidy", out, "Facts written twice, on 2 to 4 pages (1), closest first:\n",
		`  on 3 pages, "import/0", "import/1" and "import/2"; 2 wordings, the least alike 0.857:`+"\n      "+
			fmt.Sprintf("%q", drained)+"\n      "+fmt.Sprintf("%q", strings.Replace(drained, "drained", "emptied", 1))+"\n",
		"Lines on 5 or more pages, likely boilerplate (1), most pages first:\n",
		`  on 6 pages, such as "import/0", "import/1" and "import/2":`+"\n      "+fmt.Sprintf("%q", banner)+"\n")
	if strings.Contains(out, "\x1b") {
		t.Errorf("a raw control character:\n%q", out)
	}
	var line string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "on 6 pages") {
			line = tidyCode.FindString(l)
		}
	}
	if !strings.HasPrefix(line, "b-") {
		t.Fatalf("no b- code:\n%s", out)
	}
	code, out, errs := in.fipni("en", "tidy", "dismiss", line)
	if code != exitOK || out != "Dismissed "+line+" (boilerplate: import/0 import/1 import/2 +3). It stays hidden until you undismiss it, whatever changes on its pages.\n" {
		t.Errorf("dismiss: %d %q %q", code, out, errs)
	}
	if _, out, _ := in.fipni("es", "tidy"); !strings.Contains(out, "Líneas en 5 páginas o más, probablemente texto repetido (0)") ||
		!strings.Contains(out, `en 3 páginas, "import/0", "import/1" y "import/2"; 2 redacciones, la menos parecida 0.857:`) {
		t.Errorf("Spanish, after dismissing:\n%s", out)
	}
}

// A folder where most pages are orphans is one line, with how many of its
// pages and 3 of them, before the pages alone; the heading counts both. The
// folder's code dismisses it, until undismissed.
func TestTidyCommandOrphanFolder(t *testing.T) {
	in := newInstall(t)
	for i := range 12 {
		if _, err := in.store.Create(fmt.Sprintf("import/%02d", i), "T", fmt.Sprintf("Page %d.", i), nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := in.store.Create("lonely", "T", "Alone.", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	_, out, _ := in.fipni("en", "tidy")
	contains(t, "tidy", out, "Orphan pages, which no other page links to (13: 1 folder(s), one line each, and 1 page(s) alone), folders first:\n",
		`  folder "import/": 12 of its 12 pages are orphans, such as "import/00", "import/01" and "import/02"`+"\n",
		`  "lonely"  (changed `)
	if strings.Contains(out, `"import/03"`) || strings.Contains(out, "  ... and") {
		t.Errorf("a page of the folder is listed, or the list says it is cut:\n%s", out)
	}
	folder := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, `folder "import/"`) {
			folder = tidyCode.FindString(line)
		}
	}
	code, out, errs := in.fipni("en", "tidy", "dismiss", folder)
	if code != exitOK || out != "Dismissed "+folder+" (folder of orphans: import/). It stays hidden until you undismiss it, whatever changes on its pages.\n" {
		t.Errorf("dismiss: %d %q %q", code, out, errs)
	}
	_, out, _ = in.fipni("es", "tidy")
	contains(t, "Spanish", out, "Páginas huérfanas, a las que no enlaza ninguna otra página (1)", `"lonely"`)
	in.fipni("en", "tidy", "undismiss", folder)
	_, out, _ = in.fipni("es", "tidy")
	contains(t, "Spanish", out, "(13: 1 carpeta(s), una línea cada una, y 1 página(s) sueltas), las carpetas primero:",
		`  carpeta "import/": 12 de sus 12 páginas son huérfanas, como "import/00", "import/01" y "import/02"`)
}

// fipni tidy --all cuts no list and names every page of a folder of orphans,
// each with its code; --kind shows one kind; both together work; a cut list
// says --all shows the rest. A kind Fipni does not have, or --all with
// dismiss, shows how to use the command.
func TestTidyCommandAllAndKind(t *testing.T) {
	in := newInstall(t)
	for i := range 53 {
		if _, err := in.store.Create(fmt.Sprintf("top-%02d", i), "T", fmt.Sprintf("Page %d.", i), nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 12 {
		if _, err := in.store.Create(fmt.Sprintf("import/%02d", i), "T", fmt.Sprintf("Old page %d.", i), nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	_, out, _ := in.fipni("en", "tidy")
	contains(t, "tidy", out, "  ... and 4 more (fipni tidy --all shows them).\n",
		"To see every warning, uncut: fipni tidy --all. One kind only: fipni tidy --kind KIND (orphan, near_copy, stale_todo, old_source, missing_quote, fact_twice or boilerplate).\n")
	if strings.Contains(out, `"top-52"`) || strings.Contains(out, `      o-`) {
		t.Errorf("cut, but lists the last page or a folder's pages:\n%s", out)
	}
	_, out, _ = in.fipni("en", "tidy", "--all")
	contains(t, "--all", out, `"top-52"`, `folder "import/": 12 of its 12 pages are orphans`)
	if n := strings.Count(out, "\n      o-"); n != 12 || strings.Contains(out, "more (fipni tidy --all") {
		t.Errorf("--all: %d pages under the folder line:\n%s", n, out)
	}
	for _, args := range [][]string{{"tidy", "--kind", "orphan"}, {"tidy", "--kind=orphan", "--all"}} {
		_, out, _ := in.fipni("en", args...)
		if !strings.Contains(out, "Orphan pages, which no other page links to") || strings.Contains(out, "Near copies") ||
			strings.Contains(out, "Lines on 5") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	_, out, _ = in.fipni("en", "tidy", "--kind", "boilerplate")
	if !strings.Contains(out, "Lines on 5 or more pages, likely boilerplate (0)") || strings.Contains(out, "Orphan pages") {
		t.Errorf("--kind boilerplate:\n%s", out)
	}
	for _, bad := range [][]string{{"tidy", "--kind", "orphans"}, {"tidy", "--all", "dismiss", "o-00000000"},
		{"tidy", "undismiss", "o-00000000", "--kind", "orphan"}} {
		if code, _, errs := in.fipni("en", bad...); code != exitUsage || !strings.Contains(errs, "Usage: fipni tidy [--all] [--kind KIND]") {
			t.Errorf("%v: %d %q", bad, code, errs)
		}
	}
	_, out, _ = in.fipni("es", "tidy")
	contains(t, "Spanish", out, "  ... y 4 más (fipni tidy --all los muestra).", "Para ver todos los avisos, sin cortar: fipni tidy --all.")
}

// Dismissing hides a warning, until undismissed; a code no warning has, or
// one not dismissed, is refused in the person's language; each change is in
// the log as "person"; a mistyped command shows how to use it.
func TestTidyDismissCommand(t *testing.T) {
	in := newInstall(t)
	tidyPages(t, in)
	_, out, _ := in.fipni("en", "tidy")
	var near string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, `"backup/restart" and "notes/copy"`) {
			near = tidyCode.FindString(line)
		}
	}
	if !strings.HasPrefix(near, "n-") {
		t.Fatalf("no near copy code:\n%s", out)
	}

	code, out, errs := in.fipni("en", "tidy", "dismiss", strings.ToUpper(near))
	if code != exitOK || out != "Dismissed "+near+" (near copy: backup/restart notes/copy). It stays hidden until one of its pages, or its to-do, changes.\n" {
		t.Errorf("dismiss: %d %q %q", code, out, errs)
	}
	_, out, _ = in.fipni("en", "tidy")
	contains(t, "after", out, "Near copies (0), closest first:\n",
		"Dismissed, and still hidden: 1 (fipni tidy undismiss CODE shows one again).")
	if strings.Contains(out, near) {
		t.Errorf("the dismissed code is still listed:\n%s", out)
	}
	if code, out, _ := in.fipni("es", "tidy", "--data", in.dir, "dismiss", near); code != exitOK || !strings.Contains(out, "ya está descartado") {
		t.Errorf("again: %d %q", code, out)
	}

	code, _, errs = in.fipni("en", "tidy", "dismiss", "o-00000000")
	if code != exitFailed || !strings.Contains(errs, `no tidy-up warning has this code now (fipni tidy shows the codes): "o-00000000". Nothing was changed.`) {
		t.Errorf("unknown code: %d %q", code, errs)
	}
	if code, _, errs := in.fipni("es", "tidy", "undismiss", "o-00000000"); code != exitFailed ||
		!strings.Contains(errs, `ningún aviso descartado tiene este código: "o-00000000". No se ha cambiado nada.`) {
		t.Errorf("not dismissed: %d %q", code, errs)
	}

	code, out, _ = in.fipni("en", "tidy", "undismiss", near)
	if code != exitOK || out != near+" (near copy: backup/restart notes/copy) shows again in fipni tidy.\n" {
		t.Errorf("undismiss: %d %q", code, out)
	}
	if _, out, _ := in.fipni("en", "tidy"); !strings.Contains(out, near) || strings.Contains(out, "Dismissed, and still") {
		t.Errorf("not back:\n%s", out)
	}

	var logged []string
	entries, err := in.store.Activity(store.Person, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "tidy_") {
			logged = append([]string{e.Action + " " + e.Path}, logged...)
		}
	}
	if strings.Join(logged, ", ") != "tidy_dismiss "+near+", tidy_undismiss "+near {
		t.Errorf("log: %q", logged)
	}

	for _, bad := range [][]string{{"tidy", "dismiss"}, {"tidy", "undismiss"}, {"tidy", "sweep"}, {"tidy", near}, {"tidy", ""},
		{"tidy", "--all", "dismiss", near}, {"tidy", "dismiss", near, "--kind", "orphan"}} {
		if code, _, errs := in.fipni("en", bad...); code != exitUsage || !strings.Contains(errs, "Usage: fipni tidy [--all] [--kind KIND] [dismiss CODE ... | undismiss CODE ...]") {
			t.Errorf("%v: %d %q", bad, code, errs)
		}
	}
}

// Several codes in one command: a line for each, in the order typed, each with
// its own rule for coming back. One wrong code, and nothing is done or said to
// be done.
func TestTidyDismissSeveralCommand(t *testing.T) {
	in := newInstall(t)
	tidyPages(t, in)
	first := func(kind string) string {
		t.Helper()
		_, out, _ := in.fipni("en", "tidy", "--kind", kind)
		code := tidyCode.FindString(out)
		if code == "" {
			t.Fatalf("no %s:\n%s", kind, out)
		}
		return code
	}
	near, todo, fact := first("near_copy"), first("stale_todo"), first("fact_twice")

	// When the database refuses one of them, as a full disk could, the command
	// fails and does not say that anything was dismissed.
	db, err := sql.Open("sqlite", filepath.Join(in.dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER fail BEFORE INSERT ON tidy_dismissed WHEN NEW.kind = 'stale_todo' BEGIN SELECT RAISE(ABORT, 'no'); END"); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := in.fipni("en", "tidy", "dismiss", near, todo); code != exitFailed || out != "" || errs == "" {
		t.Errorf("the database refused: %d %q %q", code, out, errs)
	}
	if _, err := db.Exec("DROP TRIGGER fail"); err != nil {
		t.Fatal(err)
	}

	code, out, errs := in.fipni("en", "tidy", "dismiss", near, "o-00000000", todo, "x")
	if code != exitFailed || out != "" || !strings.Contains(errs, `: "o-00000000", "x". Nothing was changed.`) {
		t.Errorf("wrong codes: %d %q %q", code, out, errs)
	}
	if _, out, _ := in.fipni("en", "tidy"); !strings.Contains(out, near) || !strings.Contains(out, todo) || strings.Contains(out, "Dismissed, and still") {
		t.Errorf("a refused command hid something:\n%s", out)
	}

	if code, _, errs := in.fipni("en", "tidy", "dismiss", todo); code != exitOK {
		t.Fatalf("dismiss: %d %q", code, errs)
	}
	code, out, errs = in.fipni("en", "tidy", "dismiss", near, todo, fact)
	lines := strings.Split(out, "\n")
	if code != exitOK || len(lines) != 4 || !strings.HasPrefix(lines[0], "Dismissed "+near+" (near copy") ||
		lines[1] != todo+" is already dismissed, and nothing it is about has changed, so nothing was saved for it." ||
		!strings.HasPrefix(lines[2], "Dismissed "+fact+" (") || !strings.Contains(lines[2], "until its words change") {
		t.Errorf("dismiss: %d %q %q", code, out, errs)
	}
	if _, out, _ := in.fipni("en", "tidy"); !strings.Contains(out, "Dismissed, and still hidden: 3 ") {
		t.Errorf("after:\n%s", out)
	}

	code, out, errs = in.fipni("es", "tidy", "undismiss", near, "o-00000000", "x")
	if code != exitFailed || out != "" || !strings.Contains(errs, `: "o-00000000", "x". No se ha cambiado nada.`) {
		t.Errorf("undismiss, wrong codes: %d %q %q", code, out, errs)
	}
	code, out, errs = in.fipni("en", "tidy", "undismiss", fact, near)
	lines = strings.Split(out, "\n")
	if code != exitOK || len(lines) != 3 || !strings.HasPrefix(lines[0], fact+" (") || !strings.HasPrefix(lines[1], near+" (") {
		t.Errorf("undismiss: %d %q %q", code, out, errs)
	}
	if _, out, _ := in.fipni("en", "tidy"); !strings.Contains(out, near) || !strings.Contains(out, fact) || strings.Contains(out, todo) {
		t.Errorf("after undismissing two:\n%s", out)
	}
}

// Dismissing a fact written twice says what brings it back: not any edit, and
// not only undismissing it.
func TestTidyDismissFactCommand(t *testing.T) {
	in := newInstall(t)
	tidyPages(t, in)
	for lang, want := range map[string]string{
		"en": "It stays hidden until its words change on one of these pages, or the pages that say it are no longer the same. Other edits do not bring it back.",
		"es": "Seguirá oculto hasta que cambien sus palabras en una de estas páginas, o ya no esté en las mismas páginas. Los demás cambios no lo hacen volver."} {
		_, out, _ := in.fipni("en", "tidy", "--kind", "fact_twice")
		fact := tidyCode.FindString(out)
		if !strings.HasPrefix(fact, "f-") {
			t.Fatalf("no fact's code:\n%s", out)
		}
		code, out, errs := in.fipni(lang, "tidy", "dismiss", fact)
		if code != exitOK || !strings.Contains(out, " "+fact+" (") || !strings.HasSuffix(out, "). "+want+"\n") {
			t.Errorf("%s: dismiss: %d %q %q", lang, code, out, errs)
		}
		if code, _, errs := in.fipni(lang, "tidy", "undismiss", fact); code != exitOK {
			t.Fatalf("undismiss: %d %q", code, errs)
		}
	}
}

// Dismissing an old source says what brings it back: not any edit, and not only
// undismissing it.
func TestTidyDismissSourceCommand(t *testing.T) {
	in := newInstall(t)
	tidyPages(t, in)
	for lang, want := range map[string]string{
		"en": "(old source: disks). It stays hidden until the source itself changes: where it is from, the day it was checked, or its quote. Other edits do not bring it back.",
		"es": "(fuente antigua: disks). Seguirá oculto hasta que cambie la propia fuente: de dónde es, el día en que se comprobó o su cita. Los demás cambios no lo hacen volver."} {
		_, out, _ := in.fipni("en", "tidy", "--kind", "old_source")
		source := tidyCode.FindString(out)
		if !strings.HasPrefix(source, "s-") {
			t.Fatalf("no old source's code:\n%s", out)
		}
		code, out, errs := in.fipni(lang, "tidy", "dismiss", source)
		if code != exitOK || !strings.HasSuffix(out, " "+source+" "+want+"\n") {
			t.Errorf("%s: dismiss: %d %q %q", lang, code, out, errs)
		}
		if code, _, errs := in.fipni(lang, "tidy", "undismiss", source); code != exitOK {
			t.Fatalf("undismiss: %d %q", code, errs)
		}
	}
}

// Past 50 a list says how many more there are; with the AI helper on, fipni
// tidy says so, counts the pages it has not counted yet, and marks pairs
// found by meaning. It never calls the model: the address here answers
// nothing.
func TestTidyCommandMoreAndTheHelper(t *testing.T) {
	in := newInstall(t)
	text := `{"ai_url": "http://127.0.0.1:9", "ai_model": "fake-embed"}`
	if err := os.WriteFile(filepath.Join(in.dir, config.FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 53 {
		p, err := in.store.Create(fmt.Sprintf("many-%02d", i), "T", fmt.Sprintf("Page %d.", i), nil, store.Author{Name: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if err := in.store.SaveAIVector(store.AIVector{PageID: p.ID, Hash: p.Hash, Model: ai.New(settings).Model(),
				Numbers: []float32{1, 0}, Characters: 1, Chunks: []store.AIChunk{{HeadingAt: -1, Numbers: []float32{1, 0}}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	code, out, errs := in.fipni("en", "tidy")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "tidy", out, "AI helper on: near copies by meaning are included (51 page(s) not counted yet).\n",
		"Orphan pages, which no other page links to (53), least recently changed first:\n",
		"  ... and 3 more (fipni tidy --all shows them).\n",
		`"many-00" and "many-01"  (0.000 of their 3-word runs in common; alike by meaning 1.000, AI helper)`)
}

// M14 step 5: fipni tidy lists missing quotes with a code, in both languages and
// quoted, so that they cannot steer the terminal; dismissing one says what
// brings it back.
func TestTidyCommandMissingQuotes(t *testing.T) {
	in := newInstall(t)
	for lang, name := range map[string]string{"en": "missing quotes", "es": "citas que no están"} {
		_, out, _ := in.fipni(lang, "help")
		contains(t, "help", out, name)
	}
	for _, p := range []core.NewPage{
		{Path: "times", Title: "T", Content: "The backup runs at 03:00."}, {Path: "gone", Title: "T", Content: "It was here."},
		{Path: "p", Title: "T", Content: "x", Sources: []store.Source{{From: "/times", Quote: "runs at 02:00 \u202e"}, {From: "/gone", Quote: "It was here."}}},
	} {
		if _, err := in.service.Create("alice", p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := in.service.Delete("alice", "gone", 1); err != nil {
		t.Fatal(err)
	}
	_, out, _ := in.fipni("en", "tidy", "--kind", "missing_quote")
	contains(t, "tidy", out, "Quotes that are not on the Fipni page they name (2), by page:\n", `  "p", from "/times": "runs at 02:00 \u202e"`+"\n",
		`  "p", from "/gone", which is in the trash: "It was here."`+"\n")
	if strings.Contains(out, "Orphan pages") || strings.Contains(out, "\u202e") {
		t.Errorf("another kind, or a hidden character:\n%q", out)
	}
	codes := tidyCode.FindAllString(out, -1)
	if len(codes) != 2 || !strings.HasPrefix(codes[0], "q-") {
		t.Fatalf("codes: %q", codes)
	}
	_, out, _ = in.fipni("es", "tidy")
	contains(t, "Spanish", out, "Citas que no están en la página de Fipni que nombran (2), por página:", `"p", de "/gone", que está en la papelera: "It was here."`)

	code, out, errs := in.fipni("en", "tidy", "dismiss", codes[0])
	if code != exitOK || out != "Dismissed "+codes[0]+" (missing quote: p). It stays hidden until this quote, or where it says it is from, changes. Other edits do not bring it back.\n" {
		t.Errorf("dismiss: %d %q %q", code, out, errs)
	}
	if _, out, _ := in.fipni("en", "tidy"); !strings.Contains(out, "they name (1), by page:") || strings.Contains(out, codes[0]) {
		t.Errorf("after:\n%s", out)
	}
	if code, out, _ := in.fipni("es", "tidy", "undismiss", codes[0]); code != exitOK || !strings.Contains(out, "(cita que no está: p) vuelve a aparecer") {
		t.Errorf("undismiss: %d %q", code, out)
	}

	// A cut list says so.
	var many []store.Source
	for i := range 20 {
		many = append(many, store.Source{From: "/times", Quote: fmt.Sprintf("made up %d", i)})
	}
	for i := range 3 {
		if _, err := in.service.Create("alice", core.NewPage{Path: fmt.Sprintf("many-%d", i), Title: "T", Content: "x", Sources: many}); err != nil {
			t.Fatal(err)
		}
	}
	_, out, _ = in.fipni("en", "tidy", "--kind", "missing_quote")
	contains(t, "cut", out, "they name (62), by page:", "  ... and 12 more (fipni tidy --all shows them).")
}
