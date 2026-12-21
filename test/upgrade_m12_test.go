package test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// testdata/m12 is a data folder made once by the real M12 program (382c42d),
// with made-up agents, pages and values only, and kept as it was. In it:
// alice with every right; bob with pages-read; carol with pages-read and
// pages-write, and a request of hers waiting for approval;
// dave's open invite, pages-read; five pages, one edited, one moved, one in the
// trash; a fact written on two pages; two secrets (their unlock key was left
// out, so they are locked); a to-do; the person's own rule pack "my-pack", on
// for every agent; and two warnings dismissed with M12, the orphan page
// lonely/orphan and the fact written twice. The database is at version 16.

// m12Data copies testdata/m12 into a new data folder and returns it.
func m12Data(t *testing.T) string {
	t.Helper()
	dir := dataDir(t)
	err := filepath.WalkDir("testdata/m12", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dir, strings.TrimPrefix(name, filepath.Clean("testdata/m12")))
		if d.IsDir() {
			return os.MkdirAll(to, 0o700)
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// rows lists every row of every table of a database as text, sorted, with
// its version: what it holds, however SQLite laid it out in the file.
func rows(t *testing.T, file string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	out := []string{fmt.Sprint("version ", version)}
	tables, err := db.Query("SELECT name, coalesce(sql, '') FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tables.Next() {
		var name, schema string
		if err := tables.Scan(&name, &schema); err != nil {
			t.Fatal(err)
		}
		out = append(out, "table "+name+": "+schema)
		if !strings.Contains(schema, "VIRTUAL") { // its own tables hold its rows
			names = append(names, name)
		}
	}
	tables.Close()
	for _, name := range names {
		got, err := db.Query(`SELECT * FROM "` + name + `"`)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := got.Columns()
		for got.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := got.Scan(pointers...); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s %q", name, values))
		}
		got.Close()
	}
	slices.Sort(out[1:]) // the version stays first
	return out
}

// fipniTyping runs a command with an answer typed in.
func fipniTyping(t *testing.T, fipni, typed string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(fipni, args...)
	cmd.Env = append(os.Environ(), "FIPNI_LANG=en")
	cmd.Stdin = strings.NewReader(typed)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Opening a data folder made by M12: the database is upgraded after a copy of
// it is kept, everything in it is still there and still means what it meant,
// and the changes M13 made to stored things hold. Then back, the way
// docs/backups.md says, and up again.
func TestUpgradeFromM12(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix signals")
	}
	fipni := build(t)
	data := m12Data(t)
	run := func(want int, args ...string) string {
		t.Helper()
		out, err := command(fipni, append([]string{args[0], "--data", data}, args[1:]...)...)
		got := 0
		if exit, ok := err.(*exec.ExitError); ok {
			got = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("fipni %v: %v", args, err)
		}
		if got != want {
			t.Fatalf("fipni %v: exit %d, want %d:\n%s", args, got, want, out)
		}
		return out
	}
	has := func(what, out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("%s does not say %q:\n%s", what, w, out)
			}
		}
	}
	hasNot := func(what, out string, refused ...string) {
		t.Helper()
		for _, r := range refused {
			if strings.Contains(out, r) {
				t.Errorf("%s says %q:\n%s", what, r, out)
			}
		}
	}
	// Read from a copy: SQLite may add files beside a database it reads.
	original, err := os.ReadFile("testdata/m12/fipni.db")
	if err != nil {
		t.Fatal(err)
	}
	m12File := filepath.Join(t.TempDir(), "fipni.db")
	if err := os.WriteFile(m12File, original, 0o600); err != nil {
		t.Fatal(err)
	}
	m12 := rows(t, m12File)
	if m12[0] != "version 16" {
		t.Fatalf("testdata/m12 holds %s", m12[0])
	}

	// The first command to open it upgrades it, keeping a copy (finding 31).
	has("fipni check", run(0, "check"), "Check passed: files and database match.")
	copyName := filepath.Join(data, "fipni.db.before-upgrade-from-16")
	if !slices.Equal(rows(t, copyName), m12) {
		t.Error("the copy kept from before the upgrade does not hold what M12's database held")
	}
	if got := rows(t, filepath.Join(data, "fipni.db"))[0]; got != "version 21" {
		t.Errorf("upgraded to %s", got)
	}

	// Migration 17 (finding 2): no secret is handed to programs until a
	// person allows it.
	secrets := run(0, "secrets")
	has("fipni secrets", secrets, "LOCKED")
	for _, name := range []string{"DEPLOY_TOKEN", "OTHER_TOKEN"} {
		if line := lineWith(secrets, name); !strings.HasSuffix(line, "fipni run: not allowed") {
			t.Errorf("fipni secrets: %q", line)
		}
	}
	if out, err := fipniTyping(t, fipni, "y\n", "secrets", "--data", data, "allow-run", "DEPLOY_TOKEN"); err != nil {
		t.Fatalf("allow-run: %v\n%s", err, out)
	}
	if line := lineWith(run(0, "secrets"), "DEPLOY_TOKEN"); !strings.Contains(line, "fipni run: allowed since ") {
		t.Errorf("after allow-run: %q", line)
	}

	// Each key's own rights (finding 3), and a new invite without --rights
	// keeps a known agent's (finding 36).
	agents := run(0, "agents")
	has("fipni agents", agents, "may: pages-read,pages-write,secret-names,secret-create,secret-read (invited by person)")
	has("bob in fipni agents", after(agents, "  bob "), "may: pages-read (invited by person)")
	has("carol in fipni agents", after(agents, "  carol "), "may: pages-read,pages-write (invited by person)")
	has("fipni invite --replace bob", run(0, "invite", "--replace", "bob"), "Its key may: pages-read: the same rights as before for bob")
	has("bob in fipni agents", after(run(0, "agents"), "  bob "), "the open invite's key may: pages-read (invited by person)")

	// Dismissals made by M12 (findings 7 and 9): the fact's, made for a pair,
	// matches nothing now, so the fact shows once; the orphan's carries over,
	// and the page changing does not bring it back.
	has("the facts written twice", run(0, "tidy", "--kind", "fact_twice"), `on 2 pages, "garden/plan" and "garden/tools"`)
	orphans := run(0, "tidy", "--kind", "orphan")
	has("the orphans", orphans, `"garden/notes"`, `"new/moved"`)
	hasNot("the orphans", orphans, "lonely/orphan")
	page := filepath.Join(data, "pages", "lonely", "orphan.md")
	if err := os.WriteFile(page, []byte("# Orphan\n\nA made-up page that nothing links to, edited after the upgrade.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	has("fipni accept", run(0, "accept", "lonely/orphan"), `"lonely/orphan" is now at revision 2`)
	hasNot("the orphans after an edit", run(0, "tidy", "--kind", "orphan"), "lonely/orphan")
	has("undismissing the old pair", run(0, "tidy", "undismiss", "f-8210cefa"), "shows again")

	// Migration 19: no folder is shared until a person shares it.
	has("fipni share", run(0, "share"), "No folder is shared")

	// Migration 20: no agent reads new secrets until a person says so. The
	// list would show it, whether or not the secrets are locked.
	hasNot("fipni secrets", secrets, "ew secret")

	// The rest is as M12 left it.
	has("fipni rules", run(0, "rules"), "my-pack      yours, 41 bytes: on for every agent", "cleanup      built in")
	has("fipni approvals", run(0, "approvals", "--all"), `#1  carol wants to change the page "garden/plan" (revision 1): `)
	has("fipni todos", run(0, "todos"), `#1  open, for any agent, made by alice: "A made-up to-do from M12"`)

	// The start names the copy (finding 31), and agents find the pages, the
	// moved one by its old path too.
	server := start(t, fipni, data)
	for path, want := range map[string]string{"new/moved": "new/moved", "old/moved": "new/moved", "garden/tools": "garden/tools"} {
		status, page, err := server.request("GET", "/api/v1/pages/"+path, nil)
		if err != nil || status != 200 || page["path"] != want {
			t.Errorf("GET %s: %d %v %v", path, status, page["path"], err)
		}
	}
	if status, found, err := server.request("GET", "/api/v1/search?q=wheelbarrow", nil); err != nil || status != 200 || !strings.Contains(fmt.Sprint(found), "garden/tools") {
		t.Errorf("search: %d %v %v", status, found, err)
	}
	if err := server.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	has("the start", <-server.output, "fipni.db.before-upgrade-from-16, dated ")
	if err := server.cmd.Wait(); err != nil {
		t.Fatalf("unclean stop: %v", err)
	}

	// Back, as docs/backups.md says (finding 42): the copy in the place of the
	// database. What changed since the upgrade is gone from the database, and
	// the page edited since is reported, then settled by revert ("D", and step
	// 15's report of later copies). Opening it upgrades it again, and warns.
	for _, name := range []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"} {
		if err := os.Remove(filepath.Join(data, name)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	saved, err := os.ReadFile(copyName)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "fipni.db"), saved, 0o600); err != nil {
		t.Fatal(err)
	}
	has("fipni check after going back", run(1, "check"),
		"WARNING: Fipni has just upgraded the database without making a new copy of it first",
		`"pages/lonely/orphan.md": changed outside Fipni`,
		`"pages/lonely/orphan.md": saved versions newer than Fipni's database are in revisions/`)
	has("fipni revert", run(0, "revert", "lonely/orphan"), "A saved version newer than Fipni's database was moved to ")
	run(0, "check")
	if line := lineWith(run(0, "secrets"), "DEPLOY_TOKEN"); !strings.HasSuffix(line, "fipni run: not allowed") {
		t.Errorf("after going back: %q", line)
	}
	hasNot("bob in fipni agents after going back", after(run(0, "agents"), "  bob "), "open invite")
}

// lineWith returns the first line of out that contains what, or "".
func lineWith(out, what string) string {
	for line := range strings.Lines(out) {
		if strings.Contains(line, what) {
			return strings.TrimRight(line, "\n")
		}
	}
	return ""
}

// after returns an agent's lines in "fipni agents": from the line that starts
// with start up to the next agent's.
func after(out, start string) string {
	_, rest, _ := strings.Cut(out, start)
	var lines []string
	for i, line := range strings.Split(rest, "\n") {
		if i > 0 && !strings.HasPrefix(line, "                       ") {
			break
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
