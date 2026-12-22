package store

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func found(t *testing.T, s *Store, words string) []string {
	t.Helper()
	result := must[SearchResult](t)(s.Search(SearchQuery{Text: words, Limit: 50}))
	out := []string{}
	for _, h := range result.Hits {
		out = append(out, h.Path)
	}
	return out
}

func wantFound(t *testing.T, s *Store, words string, want ...string) {
	t.Helper()
	if got := found(t, s, words); !slices.Equal(got, append([]string{}, want...)) {
		t.Errorf("search %q = %v, want %v", words, got, want)
	}
}

func TestSearchFollowsEveryChange(t *testing.T) {
	s := open(t, t.TempDir())
	page := must[Page](t)(s.Create("p", "Jardín", "tomates", []string{"huerto"}, Author{}))
	for _, words := range []string{"tomates", "tomat", "TOMATES", "jardin", "jardín", "huerto"} {
		wantFound(t, s, words, "p")
	}
	must[Page](t)(s.Update("p", 1, Change{Content: text("pepinos")}))
	wantFound(t, s, "tomates")
	wantFound(t, s, "pepinos", "p")
	must[Record](t)(s.Delete("p", 2, Author{}))
	wantFound(t, s, "pepinos")
	must[Record](t)(s.Restore(page.ID, "q", Author{}))
	wantFound(t, s, "pepinos", "q")
}

func TestTitleMatchesComeFirst(t *testing.T) {
	s := open(t, t.TempDir())
	must[Page](t)(s.Create("a", "Other", "a mention of compost somewhere in a longer piece of text", nil, Author{}))
	must[Page](t)(s.Create("b", "Compost", "how to", nil, Author{}))
	wantFound(t, s, "compost", "b", "a")
	got := must[SearchResult](t)(s.Search(SearchQuery{Text: "mention", Limit: 5}))
	if !strings.Contains(got.Hits[0].Snippet, "**mention**") {
		t.Errorf("snippet: %q", got.Hits[0].Snippet)
	}
}

func TestTagRules(t *testing.T) {
	got, err := NormalizeTags([]string{" Plants ", "plants", "año", "v1.2"})
	if err != nil || !slices.Equal(got, []string{"año", "plants", "v1.2"}) {
		t.Errorf("%v, %v", got, err)
	}
	tooMany := []string{}
	for i := range 21 {
		tooMany = append(tooMany, "t"+strings.Repeat("x", i))
	}
	for _, bad := range [][]string{{""}, {"two words"}, {"a/b"}, {"#a"}, {strings.Repeat("a", 51)}, tooMany} {
		_, err := NormalizeTags(bad)
		wantErr(t, err, ErrInvalidTag)
	}
}

func TestOutsideTextNeverReachesSearch(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "original", nil, Author{}))
	put(t, dir, "pages/p.md", slurp(t, dir, "pages/p.md")+" smuggled")
	if _, _, err := s.Reindex(); err != nil {
		t.Fatal(err)
	}
	wantFound(t, s, "smuggled")
	wantFound(t, s, "original", "p")
	if _, _, err := s.Accept("p"); err != nil { // a person says yes
		t.Fatal(err)
	}
	wantFound(t, s, "smuggled", "p")
}

func TestReindexRebuildsSearch(t *testing.T) {
	s := open(t, t.TempDir())
	must[Page](t)(s.Create("p", "T", "findme", []string{"x"}, Author{}))
	if _, err := s.db.Exec("DELETE FROM search; INSERT INTO search (id, title, tags, body) VALUES ('stale', 'findme', '', 'findme')"); err != nil {
		t.Fatal(err)
	}
	wantFound(t, s, "findme")
	if _, _, err := s.Reindex(); err != nil {
		t.Fatal(err)
	}
	wantFound(t, s, "findme", "p")
	var rows int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM search").Scan(&rows); err != nil || rows != 1 {
		t.Errorf("index has %d rows, %v", rows, err)
	}
}

// A data folder made by M1 has no tags or search index. Opening it must add
// both, and keep every page.
func TestUpgradeFromM1(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	kept := must[Page](t)(s.Create("old/page", "Old page", "written before search", []string{"legacy"}, Author{}))
	must[Page](t)(s.Create("binned", "Binned", "thrown away", nil, Author{}))
	must[Record](t)(s.Delete("binned", 1, Author{}))
	s.Close()

	// Take the database back to the M1 layout.
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; DROP TABLE templates; DROP TABLE redirects; DROP TABLE rule_packs; DROP TABLE rule_uses; DROP TABLE todos; DROP TABLE secrets; DROP TABLE secret_readers; DROP TABLE agent_identities; " +
		"DROP TABLE approvals; DROP TABLE stops; " +
		"DROP TABLE meta; DROP TABLE search; DROP TABLE agents; DROP TABLE invites; DROP TABLE activity; " +
		"ALTER TABLE pages DROP COLUMN tags; ALTER TABLE pages DROP COLUMN owner; ALTER TABLE pages DROP COLUMN backup_owner; " +
		"ALTER TABLE pages DROP COLUMN updated_by; PRAGMA user_version = 1")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}

	s = open(t, dir)
	wantProblems(t, s)
	wantFound(t, s, "before", "old/page")

	// The database from before the upgrade was kept, still in the old layout.
	saved := filepath.Join(dir, "fipni.db.before-upgrade-from-1")
	old, err := sql.Open("sqlite", saved)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var version, pages int
	if err := old.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Errorf("saved copy: version %d, %v", version, err)
	}
	if err := old.QueryRow("SELECT COUNT(*) FROM pages").Scan(&pages); err != nil || pages != 2 {
		t.Errorf("saved copy: %d pages, %v", pages, err)
	}
	if info := must[os.FileInfo](t)(os.Stat(saved)); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("saved copy permissions: %v", info.Mode().Perm())
	}
	wantFound(t, s, "thrown")
	if got := must[Page](t)(s.Get("old/page")); got.ID != kept.ID || !slices.Equal(got.Tags, []string{"legacy"}) {
		t.Errorf("after upgrade: %+v", got)
	}
	if trash := must[[]Record](t)(s.Trash()); len(trash) != 1 {
		t.Errorf("trash: %v", trash)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if _, err := s.db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if later, err := Open(dir); err == nil {
		later.Close()
		t.Error("a database from a newer Fipni must be refused")
	}
	if _, err := os.Stat(filepath.Join(dir, "fipni.db")); err != nil {
		t.Error(err)
	}
}

func TestSnapshotCopyIsPrivateInAnOpenFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not use these permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "private", nil, Author{}))
	checked := false
	_, err := s.Snapshot(func(name string, _ io.Reader) error {
		if name != DatabaseName {
			return nil
		}
		for _, f := range must[[]string](t)(filepath.Glob(filepath.Join(dir, tempPrefix+"*"))) {
			checked = true
			if perm := must[os.FileInfo](t)(os.Stat(f)).Mode().Perm(); perm&0o077 != 0 {
				t.Errorf("the temporary database copy can be read by others: %v", perm)
			}
		}
		return nil
	})
	if err != nil || !checked {
		t.Errorf("snapshot: %v, copy seen: %v", err, checked)
	}
}

// The log line is saved in the same step as the change, so after any power cut
// there is exactly one line for each change that happened and none for others.
func TestLogMatchesChangesAfterPowerCuts(t *testing.T) {
	for step, happens := range map[string]bool{stepNoted: false, stepCopied: false, stepFiles: true} {
		dir := t.TempDir()
		s := open(t, dir)
		s.crash = func(now string) error {
			if now == step {
				return errPowerCut
			}
			return nil
		}
		_, err := s.Create("p", "T", "x", nil, Author{Name: "alice"})
		wantErr(t, err, errPowerCut)
		s.Close()
		s = open(t, dir)
		entries := must[[]Entry](t)(s.Activity("", 10))
		if happens {
			if len(entries) != 1 || entries[0].Agent != "alice" || entries[0].Action != "create" || entries[0].Revision != 1 {
				t.Errorf("cut after %s: %+v", step, entries)
			}
		} else if len(entries) != 0 {
			t.Errorf("cut after %s: a change that never happened is logged: %+v", step, entries)
		}
	}
}

func TestOwnersAreRebuiltFromFiles(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "x", nil, Author{Name: "alice", BackupOwner: "bob"}))
	s.Close()
	for _, name := range []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"} {
		os.Remove(filepath.Join(dir, name))
	}
	s = open(t, dir)
	if _, _, err := s.Reindex(); err != nil {
		t.Fatal(err)
	}
	if got := must[Page](t)(s.Get("p")); got.Owner != "alice" || got.BackupOwner != "bob" || got.UpdatedBy != "alice" {
		t.Errorf("%+v", got.Record)
	}
}

func TestOpenAccessNeverCreatesOrUpgrades(t *testing.T) {
	missing := t.TempDir()
	if _, err := OpenAccess(missing); err == nil {
		t.Error("opened a folder with no database")
	}
	if entries := must[[]os.DirEntry](t)(os.ReadDir(missing)); len(entries) != 0 {
		t.Errorf("created %v", entries)
	}
	dir := t.TempDir()
	s := open(t, dir)
	a := must[*Access](t)(OpenAccess(dir)) // works while the store is open
	if err := a.SaveInvite("x", "h", time.Now().Add(time.Hour), false, "pages-read,pages-write", "person"); err != nil {
		t.Error(err)
	}
	a.Close()
	if _, err := s.db.Exec("PRAGMA user_version = 3"); err != nil {
		t.Fatal(err)
	}
	_, err := OpenAccess(dir)
	wantErr(t, err, ErrNotUpgraded)
}

// "fipni invite" writes to the database while the server is saving pages.
func TestCommandsAndServerWriteTogether(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a := must[*Access](t)(OpenAccess(dir))
	defer a.Close()
	done := make(chan error)
	go func() {
		var failed error
		for i := range 150 {
			if err := a.SaveInvite("bot", fmt.Sprint("hash", i), time.Now().Add(time.Hour), false, "pages-read,pages-write", "person"); err != nil && failed == nil {
				failed = err
			}
		}
		done <- failed
	}()
	for i := range 150 {
		if _, err := s.Create(fmt.Sprintf("p%d", i), "T", "x", nil, Author{Name: "alice"}); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	if err := <-done; err != nil {
		t.Errorf("command: %v", err)
	}
	wantProblems(t, s)
}

// On a slow disk 5 seconds were too short for the test above, so both sides,
// the server and the commands, must try for longer.
func TestBothSidesTryLongEnoughForTheirTurn(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a := must[*Access](t)(OpenAccess(dir))
	defer a.Close()
	for side, db := range map[string]*sql.DB{"server": s.db, "command": a.db} {
		var milliseconds int
		if err := db.QueryRow("PRAGMA busy_timeout").Scan(&milliseconds); err != nil || milliseconds != 30000 {
			t.Errorf("%s: tries for %d ms (%v), want 30000", side, milliseconds, err)
		}
	}
}

// A transaction takes its turn when it starts, not at its first change: else what
// it read could be changed by the other side before it writes.
func TestATransactionTakesItsTurnWhenItStarts(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a := must[*Access](t)(OpenAccess(dir))
	defer a.Close()
	if _, err := s.db.Exec("PRAGMA busy_timeout = 50"); err != nil { // not 30 seconds
		t.Fatal(err)
	}
	started := must[*sql.Tx](t)(a.db.Begin())
	if _, err := s.Create("p", "T", "x", nil, Author{Name: "alice"}); err == nil {
		t.Error("the server saved a page during a command's transaction")
	}
	if err := started.Rollback(); err != nil {
		t.Fatal(err)
	}
	must[Page](t)(s.Create("p", "T", "x", nil, Author{Name: "alice"}))
}

// Revoking is protected twice: the key is erased, and a revoked agent is refused
// even if a key were still there. Each protection is tested on its own.
func TestRevokingHasTwoProtections(t *testing.T) {
	s := open(t, t.TempDir())
	join := func(name string) {
		t.Helper()
		if err := s.SaveInvite(name, "code-"+name, time.Now().Add(time.Hour), false, "pages-read,pages-write", "person"); err != nil {
			t.Fatal(err)
		}
		must[string](t)(s.Redeem("code-"+name, "key-"+name))
	}
	join("erased")
	if _, err := s.Revoke("erased"); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := s.db.QueryRow("SELECT key_hash FROM agents WHERE name = 'erased'").Scan(&left); err != nil || left != "" {
		t.Errorf("the key fingerprint is still stored: %q %v", left, err)
	}

	join("marked")
	if _, err := s.db.Exec("UPDATE agents SET revoked = 1 WHERE name = 'marked'"); err != nil {
		t.Fatal(err)
	}
	_, err := s.AgentByKey("key-marked")
	wantErr(t, err, ErrNoSuchAgent)
}

// Agents that joined before keys had rights keep everything they could do.
func TestUpgradeGivesOlderAgentsTheirRights(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if err := s.SaveInvite("old", "code-hash", time.Now().Add(time.Hour), false, "pages-read", "person"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem("code-hash", "key-hash"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveInvite("waiting", "open-hash", time.Now().Add(time.Hour), false, "pages-read", "person"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	// Take the database back to the M5 layout.
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; DROP TABLE templates; DROP TABLE redirects; DROP TABLE rule_packs; DROP TABLE rule_uses; DROP TABLE todos; DROP TABLE secrets; DROP TABLE secret_readers; DROP TABLE agent_identities; " +
		"ALTER TABLE agents DROP COLUMN last_session; ALTER TABLE agents DROP COLUMN rights; ALTER TABLE agents DROP COLUMN invited_by; " +
		"ALTER TABLE invites DROP COLUMN rights; ALTER TABLE invites DROP COLUMN invited_by; PRAGMA user_version = 5")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}

	s = open(t, dir)
	all := "pages-read,pages-write,secret-names,secret-create,secret-read"
	if rights, err := s.AgentRights("old"); err != nil || rights != all {
		t.Errorf("old agent: %q %v", rights, err)
	}
	if agent, err := s.Redeem("open-hash", "other-key-hash"); err != nil || agent != "waiting" {
		t.Fatalf("open invite: %q %v", agent, err)
	}
	if rights, err := s.AgentRights("waiting"); err != nil || rights != all {
		t.Errorf("open invite from before: %q %v", rights, err)
	}
}

// Texts gives every page in use with the text Fipni saved, exactly, and
// nothing from the trash.
func TestTextsArePagesInUse(t *testing.T) {
	s := open(t, t.TempDir())
	must[Page](t)(s.Create("b", "B", "año\n[x](/a)\n", nil, Author{}))
	must[Page](t)(s.Create("a", "A", "first", nil, Author{}))
	must[Page](t)(s.Update("a", 1, Change{Content: text("second  \n")}))
	must[Page](t)(s.Create("gone", "G", "trashed", nil, Author{}))
	must[Record](t)(s.Delete("gone", 1, Author{}))
	got := must[[]PageText](t)(s.Texts())
	var seen []string
	for _, p := range got {
		seen = append(seen, p.Path+"="+p.Content)
	}
	if want := []string{"a=second  \n", "b=año\n[x](/a)\n"}; !slices.Equal(seen, want) {
		t.Errorf("Texts = %q, want %q", seen, want)
	}
	if got[0].Revision != 2 || got[0].ID == "" {
		t.Errorf("record: %+v", got[0].Record)
	}
}

// Texts leaves out pages in the trash even if the search index held one: it
// never should, but the check does not rely on that.
func TestTextsLeaveOutTheTrashWhateverTheIndex(t *testing.T) {
	s := open(t, t.TempDir())
	gone := must[Record](t)(s.Delete(must[Page](t)(s.Create("gone", "T", "x", nil, Author{})).Path, 1, Author{}))
	if _, err := s.db.Exec("INSERT INTO search (id, title, tags, body) VALUES (?, 'T', '', 'x')", gone.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[[]PageText](t)(s.Texts()); len(got) != 0 {
		t.Errorf("Texts = %+v", got)
	}
}
