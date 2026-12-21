package test

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// A damaged database is a problem of the check, like a damaged page file: the
// server starts, says so, and serves; "fipni check" says so and fails.
func TestServeStartsAndSaysTheDatabaseIsDamaged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix signals")
	}
	fipni := build(t)
	data := dataDir(t)
	run := func() string {
		t.Helper()
		server := start(t, fipni, data)
		server.get(t, "/api/v1/index") // it serves
		if err := server.cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		out := <-server.output
		if err := server.cmd.Wait(); err != nil {
			t.Fatalf("unclean stop: %v\n%s", err, out)
		}
		return out
	}
	if out := run(); !strings.Contains(out, "Check passed") {
		t.Fatalf("a sound install starts with:\n%s", out)
	}

	// Write over one index, as a failing disk would.
	file := filepath.Join(data, "fipni.db")
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	var page, size int64
	err = db.QueryRow("SELECT rootpage, (SELECT page_size FROM pragma_page_size) FROM sqlite_master WHERE name = 'todos_created_by'").Scan(&page, &size)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(file, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(make([]byte, size), (page-1)*size); err != nil {
		t.Fatal(err)
	}
	f.Close()

	const says = "Check found 1 problem(s):\n  \"fipni.db\": the database is damaged, or could not be read\n"
	if out := run(); !strings.Contains(out, says) || !strings.Contains(out, "docs/problems.md") {
		t.Errorf("the start with a damaged database says:\n%s", out)
	}
	if out, err := command(fipni, "check", "--data", data); err == nil || !strings.Contains(out, says) {
		t.Errorf("fipni check: %v\n%s", err, out)
	}
}

// Every kind of problem has words of its own, in both languages: the start,
// "fipni check" and the health page print them.
func TestEveryProblemHasWords(t *testing.T) {
	for _, language := range []string{"en", "es"} {
		for _, kind := range []string{
			store.ProblemUnfinished, store.ProblemChanged, store.ProblemMissing, store.ProblemUnknown,
			store.ProblemCopy, store.ProblemNotOrdinary, store.ProblemDatabase, store.ProblemDatabaseCopy,
			store.ProblemLater,
		} {
			key := "problem_" + kind
			if words := i18n.New(language).T(key); words == "" || strings.Contains(words, key) {
				t.Errorf("%s: %s reads %q", language, key, words)
			}
		}
	}
}
