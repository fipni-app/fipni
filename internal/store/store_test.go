package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("error = %v, want %v", err, want)
	}
}

func kinds(t *testing.T, s *Store) []string {
	t.Helper()
	problems := must[[]Problem](t)(s.Check())
	var out []string
	for _, p := range problems {
		out = append(out, p.Kind)
	}
	return out
}

func wantProblems(t *testing.T, s *Store, want ...string) {
	t.Helper()
	got := kinds(t, s)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("problems = %v, want %v", got, want)
	}
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func slurp(t *testing.T, dir, name string) string {
	t.Helper()
	return string(must[[]byte](t)(os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))))
}

func text(s string) *string { return &s }

func TestLifeOfAPage(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	page := must[Page](t)(s.Create("garden/plan", "Plan", "first\n", nil, Author{}))

	if file := slurp(t, dir, "pages/garden/plan.md"); !strings.HasPrefix(file, "---\n") || !strings.HasSuffix(file, "---\nfirst\n") {
		t.Errorf("page file is not readable Markdown:\n%s", file)
	}
	must[Page](t)(s.Update("garden/plan", 1, Change{Content: text("second\n")}))

	got := must[Page](t)(s.Get("garden/plan"))
	if got.Content != "second\n" || got.Revision != 2 || got.Title != "Plan" || got.ChangedOutside {
		t.Errorf("got %+v", got)
	}
	if old := must[Page](t)(s.Revision(page.ID, 1)); old.Content != "first\n" {
		t.Errorf("revision 1 = %q", old.Content)
	}
	var numbers []int
	for _, v := range must[[]Version](t)(s.Versions(page.ID)) {
		numbers = append(numbers, v.Revision)
	}
	if !slices.Equal(numbers, []int{1, 2}) {
		t.Errorf("versions = %v", numbers)
	}

	must[Record](t)(s.Delete("garden/plan", 2, Author{}))
	_, err := s.Get("garden/plan")
	wantErr(t, err, ErrNotFound)
	if trash := must[[]Record](t)(s.Trash()); len(trash) != 1 || trash[0].ID != page.ID {
		t.Errorf("trash = %+v", trash)
	}
	wantProblems(t, s)

	must[Record](t)(s.Restore(page.ID, "", Author{}))
	if got := must[Page](t)(s.Get("garden/plan")); got.Content != "second\n" || got.Revision != 2 {
		t.Errorf("after restore: %+v", got)
	}
	wantProblems(t, s)
}

func TestRestoreNeverReplacesAPage(t *testing.T) {
	s := open(t, t.TempDir())
	old := must[Page](t)(s.Create("note", "Old", "old", nil, Author{}))
	must[Record](t)(s.Delete("note", 1, Author{}))
	must[Page](t)(s.Create("note", "New", "new", nil, Author{}))

	_, err := s.Restore(old.ID, "", Author{})
	wantErr(t, err, ErrExists)
	must[Record](t)(s.Restore(old.ID, "note-old", Author{}))
	for path, want := range map[string]string{"note": "new", "note-old": "old"} {
		if got := must[Page](t)(s.Get(path)); got.Content != want {
			t.Errorf("%s = %q, want %q", path, got.Content, want)
		}
	}
	wantProblems(t, s)
}

func TestRefusals(t *testing.T) {
	s := open(t, t.TempDir())
	must[Page](t)(s.Create("a", "A", "one", nil, Author{}))
	must[Page](t)(s.Update("a", 1, Change{Content: text("two")}))

	_, err := s.Create("a", "again", "", nil, Author{})
	wantErr(t, err, ErrExists)
	_, err = s.Update("a", 1, Change{Content: text("from a stale read")})
	wantErr(t, err, ErrRevision)
	_, err = s.Delete("a", 1, Author{})
	wantErr(t, err, ErrRevision)
	_, err = s.Update("nothing", 1, Change{Content: text("x")})
	wantErr(t, err, ErrNotFound)
	if got := must[Page](t)(s.Get("a")); got.Content != "two" {
		t.Errorf("a refused change altered the page: %q", got.Content)
	}
}

func TestPaths(t *testing.T) {
	for _, good := range []string{"a", "a/b/c", "año/jardín", "v1.2/notes_x-y", "日本", "console"} {
		if err := ValidPath(good); err != nil {
			t.Errorf("%q should be allowed: %v", good, err)
		}
	}
	for _, bad := range []string{"", "/a", "a/", "a//b", "..", "../x", "a/../b", "./a", ".hidden", "a.", "A", "Año",
		"a b", `a\b`, "a:b", "a*", "a\x00", "a\nb", "con", "a/nul.txt", "x.md", "x.md/y",
		"jardín", // an accent typed as a separate character
		strings.Repeat("a", 101), strings.Repeat("abcdefghi/", 90) + "a"} {
		if ValidPath(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestPageFileKeepsTextExactly(t *testing.T) {
	s := open(t, t.TempDir())
	contents := []string{"", "no newline", "---\n", "\n---\nnot a header\n---\n", "windows\r\nlines\r\n",
		"---\r\n", "\r\n---\r\nnot a header\r\n---\r\n", "  spaces  \n\n\n", "ñ 日本 🎉"}
	titles := []string{"---", "a: b", `"quoted"`, "#hash", "true", "123", "  padded  ", "{x}", "ñ"}
	for i, c := range contents {
		path := "p" + strings.Repeat("x", i)
		title := titles[i%len(titles)]
		must[Page](t)(s.Create(path, title, c, nil, Author{}))
		if got := must[Page](t)(s.Get(path)); got.Content != c || got.Title != title {
			t.Errorf("content %q title %q came back as %q, %q", c, title, got.Content, got.Title)
		}
	}
	for i, title := range titles {
		path := "t" + strings.Repeat("x", i)
		must[Page](t)(s.Create(path, title, "body", nil, Author{}))
		got := must[Page](t)(s.Get(path))
		h, body, err := decodePage([]byte(slurp(t, s.root.Name(), liveFile(path))))
		if err != nil || h.Title != title || body != "body" || got.Title != title {
			t.Errorf("title %q read from the file as %q (%v)", title, h.Title, err)
		}
	}
}

func TestOneWriter(t *testing.T) {
	dir := t.TempDir()
	first := open(t, dir)
	_, err := Open(dir)
	wantErr(t, err, ErrInUse)
	first.Close()
	open(t, dir) // free again once the first one closes
}

// Running says whether a Fipni holds the lock, and looking leaves it free.
func TestRunningSaysWhetherAFipniHoldsTheLock(t *testing.T) {
	dir := t.TempDir()
	if running, err := Running(dir); running || err != nil {
		t.Errorf("a folder no Fipni has opened: %v %v", running, err)
	}
	first := open(t, dir)
	if running, err := Running(dir); !running || err != nil {
		t.Errorf("while a Fipni holds it: %v %v", running, err)
	}
	first.Close()
	if running, err := Running(dir); running || err != nil {
		t.Errorf("once it is closed: %v %v", running, err)
	}
	open(t, dir) // looking gave the lock back
}

// --- safeguards 3, 4 and 8: power cuts ---

var errPowerCut = errors.New("power cut")

// Each kind of change is stopped after each step. After a restart the change
// must be completely done or completely absent, with nothing left to repair.
func TestPowerCuts(t *testing.T) {
	operations := []struct {
		name  string
		steps []string
		setup func(*testing.T, *Store) string // returns the page ID, if any
		run   func(*Store, string) error
		// state describes what a reader sees.
		before, after string
	}{
		{
			name: "create", steps: []string{stepNoted, stepCopied, stepFiles},
			setup:  func(*testing.T, *Store) string { return "" },
			run:    func(s *Store, _ string) error { _, err := s.Create("d/p", "T", "one", nil, Author{}); return err },
			before: "nothing", after: "live d/p r1 one",
		},
		{
			name: "update", steps: []string{stepNoted, stepCopied, stepFiles},
			setup: func(t *testing.T, s *Store) string {
				return must[Page](t)(s.Create("d/p", "T", "one", nil, Author{})).ID
			},
			run:    func(s *Store, _ string) error { _, err := s.Update("d/p", 1, Change{Content: text("two")}); return err },
			before: "live d/p r1 one", after: "live d/p r2 two",
		},
		{
			name: "delete", steps: []string{stepNoted, stepFiles},
			setup: func(t *testing.T, s *Store) string {
				return must[Page](t)(s.Create("d/p", "T", "one", nil, Author{})).ID
			},
			run:    func(s *Store, _ string) error { _, err := s.Delete("d/p", 1, Author{}); return err },
			before: "live d/p r1 one", after: "trash d/p r1",
		},
		{
			name: "restore", steps: []string{stepNoted, stepFiles},
			setup: func(t *testing.T, s *Store) string {
				id := must[Page](t)(s.Create("d/p", "T", "one", nil, Author{})).ID
				must[Record](t)(s.Delete("d/p", 1, Author{}))
				return id
			},
			run:    func(s *Store, id string) error { _, err := s.Restore(id, "e/q", Author{}); return err },
			before: "trash d/p r1", after: "live e/q r1 one; redirect d/p",
		},
		{
			name: "move", steps: []string{stepNoted, stepFiles},
			setup: func(t *testing.T, s *Store) string {
				return must[Page](t)(s.Create("d/p", "T", "one", nil, Author{})).ID
			},
			run:    func(s *Store, _ string) error { _, err := s.Move("d/p", 1, "e/q", Author{}); return err },
			before: "live d/p r1 one", after: "live e/q r1 one; redirect d/p",
		},
	}

	state := func(t *testing.T, s *Store) string {
		var out []string
		for _, r := range must[[]Record](t)(s.List()) {
			p := must[Page](t)(s.Get(r.Path))
			out = append(out, "live "+r.Path+" r"+string(rune('0'+r.Revision))+" "+p.Content)
		}
		for _, r := range must[[]Record](t)(s.Trash()) {
			out = append(out, "trash "+r.Path+" r"+string(rune('0'+r.Revision)))
		}
		// The redirect is saved in the same step that finishes the change.
		rows := must[*sql.Rows](t)(s.db.Query("SELECT path FROM redirects ORDER BY path"))
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				t.Fatal(err)
			}
			out = append(out, "redirect "+p)
		}
		rows.Close()
		if len(out) == 0 {
			return "nothing"
		}
		return strings.Join(out, "; ")
	}

	for _, op := range operations {
		for _, step := range op.steps {
			t.Run(op.name+" cut after "+step, func(t *testing.T) {
				dir := t.TempDir()
				s := open(t, dir)
				id := op.setup(t, s)
				reached := false
				s.crash = func(now string) error {
					if now == step {
						reached = true
						return errPowerCut
					}
					return nil
				}
				wantErr(t, op.run(s, id), errPowerCut)
				if !reached {
					t.Fatal("the step was never reached")
				}
				s.Close()

				s = open(t, dir)
				want := op.before
				if step == stepFiles {
					want = op.after // the files changed, so recovery finishes it
				}
				if got := state(t, s); got != want {
					t.Errorf("after restart: %q, want %q", got, want)
				}
				wantProblems(t, s)
				checkSearch(t, s)

				// Life goes on: a cancelled change can be made again.
				if want == op.before {
					if err := op.run(s, id); err != nil {
						t.Fatalf("repeating the change: %v", err)
					}
					if got := state(t, s); got != op.after {
						t.Errorf("after repeating: %q, want %q", got, op.after)
					}
					wantProblems(t, s)
				}
			})
		}
	}
}

func TestHalfWrittenTemporaryFilesAreCleared(t *testing.T) {
	dir := t.TempDir()
	open(t, dir).Close()
	put(t, dir, "pages/a/"+tempPrefix+"123", "half")
	s := open(t, dir)
	wantProblems(t, s)
	if _, err := os.Stat(filepath.Join(dir, "pages", "a", tempPrefix+"123")); err == nil {
		t.Error("temporary file is still there")
	}
}

// cutAndTamper leaves an unfinished update, then changes the file so that it
// matches neither the old nor the new version.
func cutAndTamper(t *testing.T, dir string) {
	t.Helper()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	s.crash = func(step string) error {
		if step == stepCopied {
			return errPowerCut
		}
		return nil
	}
	_, err := s.Update("p", 1, Change{Content: text("two")})
	wantErr(t, err, errPowerCut)
	s.Close()
	put(t, dir, "pages/p.md", "something else entirely")
}

func TestUnclearRecoveryBlocksOnlyThatPage(t *testing.T) {
	dir := t.TempDir()
	cutAndTamper(t, dir)
	s := open(t, dir)
	wantProblems(t, s, ProblemUnfinished)

	_, err := s.Update("p", 1, Change{Content: text("x")})
	wantErr(t, err, ErrBlocked)
	_, err = s.Delete("p", 1, Author{})
	wantErr(t, err, ErrBlocked)
	_, err = s.Create("p", "T", "x", nil, Author{})
	wantErr(t, err, ErrBlocked)
	if slurp(t, dir, "pages/p.md") != "something else entirely" {
		t.Error("the unexplained file was touched")
	}
	must[Page](t)(s.Create("other", "T", "fine", nil, Author{})) // other pages still work
}

// An unfinished move is noted under the path the page goes to, and the page is
// still at its old one. Changes there wait for the person as well: one that went
// ahead would replace the move's note, and nobody would hear of the move again.
func TestAnUnfinishedMoveBlocksThePageWhereItIs(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("old", "T", "one", nil, Author{}))
	s.crash = func(step string) error {
		if step == stepNoted {
			return errPowerCut
		}
		return nil
	}
	_, err := s.Move("old", 1, "new", Author{})
	wantErr(t, err, errPowerCut)
	s.Close()
	put(t, dir, "pages/new.md", "something else entirely")

	s = open(t, dir)
	wantProblems(t, s, ProblemUnfinished)
	_, err = s.Update("old", 1, Change{Content: text("two")})
	wantErr(t, err, ErrBlocked)
	_, err = s.Delete("old", 1, Author{})
	wantErr(t, err, ErrBlocked)
	_, err = s.Move("old", 1, "elsewhere", Author{})
	wantErr(t, err, ErrBlocked)
	wantProblems(t, s, ProblemUnfinished) // the move is still reported
	if got := must[Page](t)(s.Get("old")); got.Content != "one" || got.Revision != 1 {
		t.Errorf("the page changed: %+v", got)
	}
	s.Close()

	// The way out in docs/problems.md: take the wrong file away, start again.
	if err := os.Remove(filepath.Join(dir, "pages", "new.md")); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	wantProblems(t, s)
	must[Page](t)(s.Update("old", 1, Change{Content: text("two")}))
}

// An editor on Windows can end every line of a page file with "\r\n". The file is
// still that page: it can be read, and accepting it keeps its title, tags, owner
// and sources, with one info block and the text as the person saved it.
func TestAcceptAPageSavedWithWindowsLineEnds(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	from := []Source{{From: "the manual", Checked: "2026-12-01", Quote: "it starts: at 7"}}
	page := must[Page](t)(s.Create("p", "Title: here", "one\n--- two\n---\nthree\n", []string{"garden", "water"},
		Author{Name: "alice", BackupOwner: "bob", Sources: from}))
	saved := strings.Replace(slurp(t, dir, "pages/p.md"), "three", "three, on Windows", 1)
	put(t, dir, "pages/p.md", strings.ReplaceAll(saved, "\n", "\r\n"))

	const text = "one\r\n--- two\r\n---\r\nthree, on Windows\r\n"
	if got, err := s.Get("p"); err != nil || got.Content != text || !got.ChangedOutside {
		t.Errorf("before it is accepted: %+v, %v", got, err)
	}
	wantProblems(t, s, ProblemChanged)
	if _, _, err := s.Accept("p"); err != nil {
		t.Fatal(err)
	}
	got := must[Page](t)(s.Get("p"))
	if got.Content != text || got.ID != page.ID || got.Revision != 2 || got.Title != "Title: here" || got.ChangedOutside ||
		!slices.Equal(got.Tags, page.Tags) || got.Owner != "alice" || got.BackupOwner != "bob" || !slices.Equal(got.Sources, from) {
		t.Errorf("after accept: %+v", got)
	}
	if n := strings.Count(slurp(t, dir, "pages/p.md"), "revision:"); n != 1 {
		t.Errorf("%d info blocks in the file", n)
	}
	wantProblems(t, s)

	// Only one end of the info block saved that way, a line in it that starts with
	// dashes, and no end at all.
	for file, want := range map[string]error{
		"---\r\nid: x\ntitle: T\n---\ntext":                           nil,
		"---\nid: x\ntitle: T\n---\r\ntext":                           nil,
		"---\r\nid: x\r\ntitle: T\r\n---- \r\ntext":                   errNotAPage,
		"--- \r\nid: x\r\ntitle: T\r\n---\r\ntext":                    errNotAPage,
		"---\r\nid: x\r\ntitle: T\r\n---":                             errNotAPage,
		"---\rid: x\rtitle: T\r---\rtext":                             errNotAPage,
		"---\r\nid: x\r\n---note: by hand\r\ntitle: T\r\n---\r\ntext": nil, // only starts with dashes
	} {
		h, content, err := decodePage([]byte(file))
		if !errors.Is(err, want) || err == nil && (h.Title != "T" || content != "text") {
			t.Errorf("%q: title %q, text %q, %v", file, h.Title, content, err)
		}
	}
}

func TestResolvingABlockedPage(t *testing.T) {
	for _, choice := range []string{"accept", "revert"} {
		t.Run(choice, func(t *testing.T) {
			dir := t.TempDir()
			cutAndTamper(t, dir)
			s := open(t, dir)
			resolve, want := s.Accept, "something else entirely"
			if choice == "revert" {
				resolve, want = s.Revert, "one"
			}
			_, kept, err := resolve("p")
			if err != nil {
				t.Fatal(err)
			}
			if got := must[Page](t)(s.Get("p")); got.Content != want {
				t.Errorf("content = %q, want %q", got.Content, want)
			}
			if slurp(t, dir, kept.File) != "something else entirely" {
				t.Error("the replaced file was not kept")
			}
			// The unfinished new version is set aside, not thrown away.
			aside := must[[]string](t)(filepath.Glob(filepath.Join(dir, "conflicts", "*-unfinished-*")))
			if len(aside) != 1 {
				t.Errorf("unfinished version not kept: %v", aside)
			}
			wantProblems(t, s)
		})
	}
}

func TestUnreadableTargetDoesNotStopStartup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need special rights on Windows")
	}
	dir := t.TempDir()
	cutAndTamper(t, dir)
	file := filepath.Join(dir, "pages", "p.md")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", file); err != nil {
		t.Fatal(err)
	}
	wantProblems(t, open(t, dir), ProblemUnfinished)
}

// --- safeguards 5 and 6: changes made outside Fipni ---

func TestOutsideEditIsNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	edited := slurp(t, dir, "pages/p.md") + " plus a hand edit"
	put(t, dir, "pages/p.md", edited)

	wantProblems(t, s, ProblemChanged)
	if got := must[Page](t)(s.Get("p")); !got.ChangedOutside {
		t.Error("reading should say the file was changed outside")
	}
	_, err := s.Update("p", 1, Change{Content: text("two")})
	wantErr(t, err, ErrOutsideChange)
	_, err = s.Delete("p", 1, Author{})
	wantErr(t, err, ErrOutsideChange)
	if slurp(t, dir, "pages/p.md") != edited {
		t.Error("the hand edit was altered")
	}

	added, problems, err := s.Reindex()
	if err != nil || added != 0 || len(problems) != 1 || slurp(t, dir, "pages/p.md") != edited {
		t.Errorf("reindex must not accept the change: added %d, %v, %v", added, problems, err)
	}
}

func TestAcceptAndRevert(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	page := must[Page](t)(s.Create("p", "T", "one", nil, Author{}))

	put(t, dir, "pages/p.md", "typed by hand")
	_, kept, err := s.Accept("p")
	if err != nil {
		t.Fatal(err)
	}
	if got := must[Page](t)(s.Get("p")); got.Content != "typed by hand" || got.Revision != 2 || got.Title != "T" || got.ID != page.ID {
		t.Errorf("after accept: %+v", got)
	}
	if slurp(t, dir, kept.File) != "typed by hand" {
		t.Error("original bytes not kept")
	}
	if old := must[Page](t)(s.Revision(page.ID, 1)); old.Content != "one" {
		t.Error("history lost")
	}

	put(t, dir, "pages/p.md", "unwanted")
	_, kept, err = s.Revert("p")
	if err != nil || slurp(t, dir, kept.File) != "unwanted" {
		t.Fatalf("revert: %v", err)
	}
	if got := must[Page](t)(s.Get("p")); got.Content != "typed by hand" || got.ChangedOutside {
		t.Errorf("after revert: %+v", got)
	}

	if err := os.Remove(filepath.Join(dir, "pages", "p.md")); err != nil {
		t.Fatal(err)
	}
	wantProblems(t, s, ProblemMissing)
	_, _, err = s.Accept("p")
	wantErr(t, err, ErrCannotResolve) // accept never turns into a delete
	if _, _, err = s.Revert("p"); err != nil {
		t.Fatal(err)
	}
	wantProblems(t, s)

	_, _, err = s.Accept("p")
	wantErr(t, err, ErrCannotResolve) // nothing to accept

	put(t, dir, "pages/new/by-hand.md", "hello")
	wantProblems(t, s, ProblemUnknown)
	_, err = s.Create("new/by-hand", "T", "would overwrite", nil, Author{})
	wantErr(t, err, ErrOutsideChange)
	if _, _, err = s.Accept("new/by-hand"); err != nil {
		t.Fatal(err)
	}
	if got := must[Page](t)(s.Get("new/by-hand")); got.Content != "hello" || got.Title != "by-hand" {
		t.Errorf("imported: %+v", got)
	}
	wantProblems(t, s)
}

func TestDamagedTrashAndCopies(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	page := must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	must[Record](t)(s.Delete("p", 1, Author{}))
	trashed := "trash/" + page.ID + "/p.md"

	put(t, dir, trashed, "damaged")
	wantProblems(t, s, ProblemChanged)
	_, err := s.Restore(page.ID, "", Author{})
	wantErr(t, err, ErrOutsideChange)
	if _, _, err := s.Revert(page.ID); err != nil {
		t.Fatal(err)
	}
	wantProblems(t, s)

	put(t, dir, "revisions/"+page.ID+"/1.md", "damaged")
	wantProblems(t, s, ProblemCopy)
	_, _, err = s.Revert(page.ID)
	wantErr(t, err, ErrCannotResolve) // never restore from a damaged copy
}

func TestLinksCannotLeaveTheDataFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need special rights on Windows")
	}
	dir, outside := t.TempDir(), t.TempDir()
	s := open(t, dir)
	if err := os.Symlink(outside, filepath.Join(dir, "pages", "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("escape/p", "T", "secret", nil, Author{}); err == nil {
		t.Error("creating through a link should fail")
	}
	if entries := must[[]os.DirEntry](t)(os.ReadDir(outside)); len(entries) != 0 {
		t.Errorf("something was written outside: %v", entries)
	}
}

// --- safeguard 7: rebuilding from files ---

func TestReindexAfterLosingTheDatabase(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	kept := must[Page](t)(s.Create("a/kept", "Kept", "k1", nil, Author{}))
	must[Page](t)(s.Update("a/kept", 1, Change{Content: text("k2")}))
	gone := must[Page](t)(s.Create("gone", "Gone", "g", nil, Author{}))
	must[Record](t)(s.Delete("gone", 1, Author{}))
	must[Page](t)(s.Create("edited", "E", "e", nil, Author{}))
	s.Close()
	for _, name := range []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"} {
		os.Remove(filepath.Join(dir, name))
	}
	put(t, dir, "pages/edited.md", slurp(t, dir, "pages/edited.md")+"changed while away")
	before := slurp(t, dir, "pages/a/kept.md")

	s = open(t, dir)
	added, problems, err := s.Reindex()
	if err != nil {
		t.Fatal(err)
	}
	if added != 2 || len(problems) != 1 || problems[0].File != "pages/edited.md" {
		t.Errorf("added %d, problems %v", added, problems)
	}
	if got := must[Page](t)(s.Get("a/kept")); got.ID != kept.ID || got.Revision != 2 || got.Content != "k2" || !got.Created.Equal(kept.Created) {
		t.Errorf("rebuilt: %+v", got)
	}
	if trash := must[[]Record](t)(s.Trash()); len(trash) != 1 || trash[0].ID != gone.ID || trash[0].Path != "gone" {
		t.Errorf("trash: %+v", trash)
	}
	if slurp(t, dir, "pages/a/kept.md") != before {
		t.Error("reindex changed a file")
	}
}

func TestReindexRefusesAnOlderCopy(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	first := slurp(t, dir, "pages/p.md")
	must[Page](t)(s.Update("p", 1, Change{Content: text("two")}))
	s.Close()
	os.Remove(filepath.Join(dir, "fipni.db"))
	put(t, dir, "pages/p.md", first) // an out-of-date file

	added, problems, err := open(t, dir).Reindex()
	if err != nil || added != 0 || len(problems) != 1 {
		t.Errorf("added %d, problems %v, %v", added, problems, err)
	}
}

func TestDatabaseIsPrivateInAnOpenFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not use these permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil { // a folder others can look into
		t.Fatal(err)
	}
	s := open(t, dir)
	must[Page](t)(s.Create("p", "private title", "x", nil, Author{}))
	found := must[[]string](t)(filepath.Glob(filepath.Join(dir, "fipni.db*")))
	for _, name := range found {
		info := must[os.FileInfo](t)(os.Stat(name))
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s can be read by others: %v", filepath.Base(name), info.Mode().Perm())
		}
	}
}

func TestAcceptRefusesWhatIsNotText(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	for _, bad := range []string{"bad \xff byte", "zero \x00 byte"} {
		put(t, dir, "pages/p.md", bad)
		_, _, err := s.Accept("p")
		wantErr(t, err, ErrCannotResolve)
		if slurp(t, dir, "pages/p.md") != bad {
			t.Error("the refused file was changed")
		}
	}
}

// Safeguard 2: saving must put a new file in place and never write into the old
// one. A second name for the old file shows whether its content was touched.
func TestSavingNeverWritesIntoTheOldFile(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	old := slurp(t, dir, "pages/p.md")
	if err := os.Link(filepath.Join(dir, "pages", "p.md"), filepath.Join(dir, "second-name")); err != nil {
		t.Skipf("this file system has no second names for files: %v", err)
	}
	must[Page](t)(s.Update("p", 1, Change{Content: text("two")}))
	if got := slurp(t, dir, "second-name"); got != old {
		t.Errorf("the old file was written into:\n%s", got)
	}
}

// checkSearch requires that every page in use, and nothing else, can be found by
// its current text.
func checkSearch(t *testing.T, s *Store) {
	t.Helper()
	live := must[[]Record](t)(s.List())
	for _, r := range live {
		wantFound(t, s, must[Page](t)(s.Get(r.Path)).Content, r.Path)
	}
	var rows int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM search").Scan(&rows); err != nil || rows != len(live) {
		t.Errorf("search index has %d entries for %d pages (%v)", rows, len(live), err)
	}
}

// SyncFolder is what keeps a renamed file's name after a power cut. A power
// cut cannot be tested here; this shows it works on a folder, and reports a
// folder that is not there instead of quietly doing nothing.
func TestSyncFolder(t *testing.T) {
	dir := t.TempDir()
	if err := SyncFolder(dir); err != nil {
		t.Errorf("SyncFolder on a folder: %v", err)
	}
	if err := SyncFolder(filepath.Join(dir, "missing")); err == nil {
		t.Error("SyncFolder on a missing folder said nothing")
	}
}
