package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// Scrubbing any sample leaves nothing the scanner would find.
func TestScrubTakesOutEverySample(t *testing.T) {
	for name, text := range secretSamples() {
		got, parts := Scrub("before\n"+text+"\nafter", nil)
		if parts == 0 || len(FindSecrets("content", got)) != 0 {
			t.Errorf("%s: %d parts, left %q", name, parts, got)
		}
		// A key header with no end takes the rest with it (tested below).
		unended := strings.HasSuffix(got, "private key") && !strings.Contains(text, "-----END")
		if !strings.HasPrefix(got, "before\n") || !unended && !strings.HasSuffix(got, "\nafter") {
			t.Errorf("%s: other lines changed: %q", name, got)
		}
	}
}

// A private key block goes whole: the lines under the header are the key.
func TestScrubTakesOutWholeKeyBlocks(t *testing.T) {
	body := fake("MIIEow", "IBAAKCAQEA", strings.Repeat("x", 40))
	block := fake("-----BEGIN ", "RSA PRIVATE KEY-----\n", body, "\n", body, "\n-----END ", "RSA PRIVATE KEY-----")
	got, parts := Scrub("intro\n"+block+"\noutro", nil)
	if got != "intro\n[redacted] private key\noutro" || parts != 1 {
		t.Errorf("%q, %d parts", got, parts)
	}
	// With no end, the rest of the text goes: better too much than a key left.
	got, _ = Scrub("intro\n"+fake("-----BEGIN ", "OPENSSH PRIVATE KEY-----\n", body), nil)
	if got != "intro\n[redacted] private key" {
		t.Errorf("no end: %q", got)
	}
	putty := fake("PuTTY-User", "-Key-File-3: ssh-ed25519\nEncryption: none\nPrivate-Lines: 1\n", body, "\nPrivate-MAC: ", body)
	if got, _ = Scrub(putty+"\nafter", nil); got != "[redacted] private key\nafter" {
		t.Errorf("putty: %q", got)
	}
}

func TestScrubKeepsWhatItMust(t *testing.T) {
	for _, text := range []string{"TOKEN=<in Fipni secrets>", "password: ********", "| Token | 2026-12-14 |", "an ordinary line", ""} {
		if got, parts := Scrub(text, nil); got != text || parts != 0 {
			t.Errorf("%q became %q (%d parts)", text, got, parts)
		}
	}
	// Only the value goes, so the line still says what was there.
	if got, _ := Scrub(fake("PASSWORD=", "Tr0ub4dor&3 # db"), nil); got != "PASSWORD=[redacted] # db" {
		t.Errorf("%q", got)
	}
	// What ends a value is judged apart from it, but goes with it: it may be
	// the secret's last character.
	if got, _ := Scrub(fake("password: ", "hunter2hunter2! # db"), nil); got != "password: [redacted] # db" {
		t.Errorf("%q", got)
	}
	// Every value of a line goes, and the words between them stay.
	two := fake("token: somewhere, password: ", "hunter2hunter2", " and api_key=", "k3y-v4lu3-123", " end")
	if got, parts := Scrub(two, nil); got != "token: somewhere, password: [redacted] and api_key=[redacted] end" || parts != 2 {
		t.Errorf("%q %d", got, parts)
	}
	// A name inside a value that goes is part of that value.
	if got, parts := Scrub(fake("password: token=", "hunter2hunter2"), nil); got != "password: [redacted]" || parts != 1 {
		t.Errorf("%q %d", got, parts)
	}
	// In a table only the value's cell changes, with the marks that touch it. A
	// bar written \\| is a character of the value.
	for text, want := range map[string]string{
		fake("| password | ", "hunter2hunter2", " | db 2 |"):                      "| password | [redacted] | db 2 |",
		fake("|password|", "hunter2hunter2", "|db 2|"):                            "|password|[redacted]|db 2|",
		fake("| password | ", "hunter2\\|hunter2", " | db 2 |"):                   "| password | [redacted] | db 2 |",
		fake("| password | **`", "hunter2hunter2", "`** | db 2 |"):                "| password | **`[redacted]`** | db 2 |",
		fake("**Password:** ", "*hunter2hunter2", " # db"):                        "**Password:** [redacted] # db",
		fake("password: ", "hunter2|hunter2", " # db"):                            "password: [redacted] # db",
		fake("key gl", "pat-", strings.Repeat("Ab", 14), ".01.", "0w1234567 end"): "key [redacted] end",
		// A list of packages or a command that passes stays; a secret after it goes.
		fake("The 2026-12-17 pass: libtiff6, ntfy 2.38.2, token: ", "hunter2hunter2", " end"):       "The 2026-12-17 pass: libtiff6, ntfy 2.38.2, token: [redacted] end",
		fake("No password: `DISPLAY=:0 ASK=/usr/bin/ask sudo -A x --token=", "hunter2hunter2", "`"): "No password: `DISPLAY=:0 ASK=/usr/bin/ask sudo -A x --token=[redacted]`",
	} {
		if got, parts := Scrub(text, nil); got != want || parts != 1 {
			t.Errorf("%q %d, want %q", got, parts, want)
		}
	}
	if got, parts := Scrub("one\nmy pin is 4321\nthree", []int{2}); got != "one\n[redacted]\nthree" || parts != 1 {
		t.Errorf("by line: %q %d", got, parts)
	}
}

// redactFixture is a store with pages written straight to it, as an older
// Fipni, without the scanner, would have.
func redactFixture(t *testing.T) (*store.Store, *Service, string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, config.Default())
	s.joinAll(t, "alice")
	return st, s, fake("gh", "p_", strings.Repeat("R9", 18))
}

// An earlier version is scrubbed in place; the current one, the history and
// the log are left alone, apart from a line saying a redaction happened.
func TestRedactAnEarlierVersion(t *testing.T) {
	st, s, value := redactFixture(t)
	page, err := st.Create("notes", "Notes", "deploy notes\ntoken "+value+"\nend", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "notes", 1, store.Change{Content: str("deploy notes\nthe token is in Fipni's secrets\nend")}); err != nil {
		t.Fatal(err)
	}

	r, steps, err := PlanRedact(st, "notes", 0, nil, nil)
	if err != nil || len(steps) != 1 || steps[0].Revision != 1 || steps[0].Current || steps[0].Findings[0].Line != 2 {
		t.Fatalf("plan: %+v %v", steps, err)
	}
	if r.ID != page.ID {
		t.Errorf("found %s", r.ID)
	}
	if old, _ := st.Revision(page.ID, 1); !strings.Contains(old.Content, value) {
		t.Fatal("the plan changed something")
	}

	if _, _, err := Redact(st, "notes", 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	old, err := st.Revision(page.ID, 1)
	if err != nil || old.Content != "deploy notes\ntoken [redacted]\nend" {
		t.Errorf("revision 1: %q %v", old.Content, err)
	}
	if old.UpdatedBy != "alice" || old.Revision != 1 {
		t.Errorf("revision 1 lost its author or number: %+v", old.Record)
	}
	now, _ := s.read("notes")
	if now.Revision != 2 || now.Content != "deploy notes\nthe token is in Fipni's secrets\nend" {
		t.Errorf("the current version changed: %+v", now.Page)
	}
	if problems, err := st.Check(); err != nil || len(problems) != 0 {
		t.Errorf("check: %v %v", problems, err)
	}

	entries, _ := st.Activity("", 20)
	var log []string
	for _, e := range entries {
		if strings.Contains(e.Path+e.Detail, value) {
			t.Errorf("the log holds the value: %+v", e)
		}
		log = append(log, strings.Join([]string{e.Agent, e.Action, e.Detail}, " "))
	}
	if !slices.Contains(log, "person redact revision 1: 1 taken out") || !slices.Contains(log, "alice create ") {
		t.Errorf("log: %q", log)
	}

	// Doing it again finds nothing more.
	if _, steps, err := PlanRedact(st, "notes", 0, nil, nil); err != nil || len(steps) != 0 {
		t.Errorf("second plan: %+v %v", steps, err)
	}
}

// The current version is never rewritten in place: the scrubbed text becomes
// a new version by "person", and the old copy is scrubbed too. Search no
// longer finds the value.
func TestRedactTheCurrentVersion(t *testing.T) {
	st, s, value := redactFixture(t)
	page, err := st.Create("notes", "Notes", "token "+value, nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if found, _ := st.Search(store.SearchQuery{Text: value, Limit: 5}); len(found.Hits) != 1 {
		t.Fatalf("search before: %+v", found)
	}
	_, steps, err := Redact(st, page.ID, 0, nil, nil)
	if err != nil || len(steps) != 1 || !steps[0].Current {
		t.Fatalf("%+v %v", steps, err)
	}
	now, err := s.read("notes")
	if err != nil || now.Revision != 2 || now.UpdatedBy != store.Person || now.Content != "token [redacted]" {
		t.Errorf("now: %+v %v", now.Page, err)
	}
	if saved, _ := st.Revision(page.ID, 2); saved.UpdatedBy != store.Person {
		t.Errorf("the saved file names %q as the author", saved.UpdatedBy)
	}
	if old, _ := st.Revision(page.ID, 1); old.Content != "token [redacted]" || old.UpdatedBy != "alice" {
		t.Errorf("revision 1: %+v", old)
	}
	if found, _ := st.Search(store.SearchQuery{Text: value, Limit: 5}); len(found.Hits) != 0 {
		t.Errorf("search still finds it: %+v", found)
	}
	if problems, err := st.Check(); err != nil || len(problems) != 0 {
		t.Errorf("check: %v %v", problems, err)
	}
}

// A page in the trash is found by its ID, and stays in the trash.
func TestRedactAPageInTheTrash(t *testing.T) {
	st, _, value := redactFixture(t)
	page, err := st.Create("binned", "T", "token "+value, nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Delete("binned", 1, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Redact(st, page.ID, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	r, err := st.Trashed(page.ID)
	if err != nil || r.Revision != 2 {
		t.Errorf("trashed: %+v %v", r, err)
	}
	for _, n := range []int{1, 2} {
		if p, _ := st.Revision(page.ID, n); strings.Contains(p.Content, value) {
			t.Errorf("revision %d still holds it", n)
		}
	}
	if problems, err := st.Check(); err != nil || len(problems) != 0 {
		t.Errorf("check: %v %v", problems, err)
	}
}

// A person can take out a line the scanner does not recognise, in one version.
func TestRedactNamedLines(t *testing.T) {
	st, s, _ := redactFixture(t)
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "door code\n4321\nend"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "p", 1, store.Change{Content: str("door code changed\nsee the person\nend")}); err != nil {
		t.Fatal(err)
	}
	_, _, err := PlanRedact(st, "p", 0, []int{2}, nil)
	want(t, err, ErrInvalid)
	_, _, err = PlanRedact(st, "p", 1, []int{4}, nil)
	want(t, err, ErrInvalid)
	if _, _, err := Redact(st, "p", 1, []int{2}, nil); err != nil {
		t.Fatal(err)
	}
	page, _ := s.read("p")
	if old, _ := st.Revision(page.ID, 1); old.Content != "door code\n[redacted]\nend" {
		t.Errorf("%q", old.Content)
	}
	if page.Revision != 2 {
		t.Errorf("a new version was made: %d", page.Revision)
	}
}

func TestRedactUnknownPage(t *testing.T) {
	st, _, _ := redactFixture(t)
	for _, target := range []string{"missing", "0123456789abcdef0123456789abcdef", "../x"} {
		if _, _, err := PlanRedact(st, target, 0, nil, nil); err == nil {
			t.Errorf("%q: found", target)
		}
	}
}

// A secret in a title is taken out too.
func TestRedactATitle(t *testing.T) {
	st, s, value := redactFixture(t)
	page, err := st.Create("p", "token "+value, "body", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	_, steps, err := Redact(st, "p", 0, nil, nil)
	if err != nil || len(steps) != 1 || steps[0].Findings[0].Field != "title" {
		t.Fatalf("%+v %v", steps, err)
	}
	for _, n := range []int{1, 2} {
		if p, _ := st.Revision(page.ID, n); p.Title != "token [redacted]" {
			t.Errorf("revision %d title: %q", n, p.Title)
		}
	}
	if now, _ := s.read("p"); now.Title != "token [redacted]" {
		t.Errorf("record title: %q", now.Title)
	}
}

// A page file changed outside Fipni is never written over by a redaction: the
// person decides first, with accept or revert.
func TestRedactLeavesAnOutsideChangeAlone(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	value := fake("gh", "p_", strings.Repeat("R9", 18))
	page, err := st.Create("p", "T", "token "+value, nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "pages", "p.md")
	if err := os.WriteFile(file, []byte("edited by hand"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = Redact(st, "p", 0, nil, nil)
	want(t, err, store.ErrOutsideChange)
	if data, _ := os.ReadFile(file); string(data) != "edited by hand" {
		t.Errorf("the file was written over: %q", data)
	}
	if r, _ := st.Find(page.ID); r.Revision != 1 {
		t.Errorf("a version was added: %d", r.Revision)
	}
}
