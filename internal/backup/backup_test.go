package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

type install struct {
	t         *testing.T
	data, dir string // data folder and backup folder
	s         *store.Store
	clock     time.Time
}

func newInstall(t *testing.T) *install {
	t.Helper()
	base := t.TempDir()
	in := &install{t: t, data: filepath.Join(base, "data"), dir: filepath.Join(base, "backups"),
		clock: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	in.open()
	return in
}

func (in *install) open() {
	in.t.Helper()
	s, err := store.Open(in.data)
	if err != nil {
		in.t.Fatal(err)
	}
	in.t.Cleanup(func() { s.Close() })
	in.s = s
}

func (in *install) options(kind string, keep int) Options {
	return Options{DataDir: in.data, Dir: in.dir, Kind: kind, Keep: keep, Version: "test",
		Now: func() time.Time { return in.clock }}
}

// backup makes a backup an hour after the last one.
func (in *install) backup(kind string, keep int) Result {
	in.t.Helper()
	in.clock = in.clock.Add(time.Hour)
	r, err := Create(in.s, in.options(kind, keep))
	if err != nil {
		in.t.Fatal(err)
	}
	return r
}

// fill makes pages with history, tags, a trashed page, a conflict copy and a
// settings file: one of everything.
func (in *install) fill() {
	in.t.Helper()
	check := func(err error) {
		if err != nil {
			in.t.Fatal(err)
		}
	}
	_, err := in.s.Create("a/b/deep", "Deep ñ", "version one\n", []string{"x"}, store.Author{})
	check(err)
	two := "version two\n"
	_, err = in.s.Update("a/b/deep", 1, store.Change{Content: &two})
	check(err)
	_, err = in.s.Create("binned", "Binned", "in the trash", nil, store.Author{})
	check(err)
	_, err = in.s.Delete("binned", 1, store.Author{})
	check(err)
	_, err = in.s.Create("edited", "Edited", "before", nil, store.Author{})
	check(err)
	write(in.t, filepath.Join(in.data, "pages", "edited.md"), "typed by hand")
	_, _, err = in.s.Accept("edited") // leaves a copy in conflicts/
	check(err)
	write(in.t, filepath.Join(in.data, "config.json"), `{"depth_warning":7}`)
}

func write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// files returns every file under dir with its content, leaving out what is not
// part of a backup.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, name)
		rel = filepath.ToSlash(rel)
		if rel == "lock" || rel == "token" || strings.HasPrefix(rel, "fipni.db") {
			return nil
		}
		data, err := os.ReadFile(name)
		out[rel] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// describe is everything the database knows, as text.
func describe(t *testing.T, s *store.Store) string {
	t.Helper()
	live, err1 := s.List()
	trash, err2 := s.Trash()
	found, err3 := s.Search(store.SearchQuery{Text: "version", Limit: 10})
	data, err4 := json.Marshal([]any{s.InstallID(), live, trash, found})
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The M3 promise: wipe an install and get everything back.
func TestWipeAndGetEverythingBack(t *testing.T) {
	in := newInstall(t)
	in.fill()
	write(t, filepath.Join(in.data, "token"), "a-fake-token")
	wantFiles, wantRecords := files(t, in.data), describe(t, in.s)
	made := in.backup(Manual, 3)

	in.s.Close()
	if err := os.RemoveAll(in.data); err != nil {
		t.Fatal(err)
	}
	m, problems, err := Restore(made.File, in.data)
	if err != nil || len(problems) != 0 || m.Pages != 2 || m.Trashed != 1 {
		t.Fatalf("restore: %+v, %v, %v", m, problems, err)
	}
	got := files(t, in.data)
	if len(got) != len(wantFiles) {
		t.Errorf("%d files restored, want %d", len(got), len(wantFiles))
	}
	for name, content := range wantFiles {
		if got[name] != content {
			t.Errorf("%s differs after restore", name)
		}
	}
	for _, kind := range []string{"pages/", "revisions/", "trash/", "conflicts/", "config.json"} {
		if !slices.ContainsFunc(slices.Collect(mapKeys(got)), func(n string) bool { return strings.HasPrefix(n, kind) }) {
			t.Errorf("the test data has nothing under %s", kind)
		}
	}
	if _, err := os.Stat(filepath.Join(in.data, "token")); err == nil {
		t.Error("the token came back from the backup")
	}
	in.open()
	if got := describe(t, in.s); got != wantRecords {
		t.Errorf("database differs:\n got %s\nwant %s", got, wantRecords)
	}
}

func mapKeys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func TestBackupHoldsNoTokenAndIsPrivate(t *testing.T) {
	in := newInstall(t)
	in.fill()
	write(t, filepath.Join(in.data, "token"), "a-fake-token")
	write(t, filepath.Join(in.data, "tls", "key.pem"), "a-fake-certificate-key")
	made := in.backup(Manual, 1)
	m, err := Verify(made.File)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range m.Files {
		if f.Name == "token" || f.Name == "lock" || strings.HasPrefix(f.Name, "tls/") || strings.Contains(f.Name, ".fipni-tmp-") {
			t.Errorf("%s is in the backup", f.Name)
		}
	}
	if info, _ := os.Stat(made.File); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("backup permissions: %v", info.Mode().Perm())
	}
}

// Safeguard 9: pages change while backups are made. Every backup must restore
// into files and a database that agree.
func TestBackupsMadeDuringChangesMatch(t *testing.T) {
	in := newInstall(t)
	for i := range 5 {
		if _, err := in.s.Create(fmt.Sprintf("p%d", i), "T", "1", nil, store.Author{}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	var writers sync.WaitGroup
	writes := 0
	writers.Add(1)
	go func() {
		defer writers.Done()
		revision := map[int]int{0: 1, 1: 1, 2: 1, 3: 1, 4: 1}
		for i := 0; ctx.Err() == nil; i++ {
			n := i % 5
			content := fmt.Sprint(revision[n] + 1)
			if _, err := in.s.Update(fmt.Sprintf("p%d", n), revision[n], store.Change{Content: &content}); err != nil {
				t.Error(err)
				return
			}
			revision[n]++
			writes++
		}
	}()
	var made []string
	for range 8 {
		time.Sleep(10 * time.Millisecond)
		made = append(made, in.backup(Manual, 1).File)
	}
	stop()
	writers.Wait()

	distinct := map[string]bool{}
	for i, file := range made {
		target := filepath.Join(t.TempDir(), "restored")
		_, problems, err := Restore(file, target)
		if err != nil || len(problems) != 0 {
			t.Fatalf("backup %d: %v, problems %v", i, err, problems)
		}
		s, err := store.Open(target)
		if err != nil {
			t.Fatal(err)
		}
		pages, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		state := ""
		for _, r := range pages {
			p, err := s.Get(r.Path)
			if err != nil || p.Content != fmt.Sprint(r.Revision) {
				t.Errorf("backup %d: %s revision %d holds %q, %v", i, r.Path, r.Revision, p.Content, err)
			}
			state += fmt.Sprint(r.Revision, ",")
		}
		distinct[state] = true
		s.Close()
	}
	if len(distinct) < 2 {
		t.Errorf("the writer was not active during the backups (%d writes)", writes)
	}
	t.Logf("%d writes happened; the 8 backups captured %d different moments", writes, len(distinct))
}

// rewrite makes a changed copy of a backup.
func rewrite(t *testing.T, source string, change func(m *Manifest, content map[string][]byte)) string {
	t.Helper()
	archive, err := zip.OpenReader(source)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var m Manifest
	content := map[string][]byte{}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == manifestName {
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
		} else {
			content[f.Name] = data
		}
	}
	change(&m, content)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, data := range content {
		f, _ := w.Create(name)
		f.Write(data)
	}
	if m.Format != -1 { // -1: leave the manifest out
		f, _ := w.Create(manifestName)
		json.NewEncoder(f).Encode(m)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "changed.zip")
	write(t, name, out.String())
	return name
}

// add puts a file into a backup with a correct entry in the manifest, so only
// the rule about names can catch it.
func add(name, data string) func(*Manifest, map[string][]byte) {
	return func(m *Manifest, content map[string][]byte) {
		sum := sha256.Sum256([]byte(data))
		content[name] = []byte(data)
		m.Files = append(m.Files, FileEntry{name, int64(len(data)), hex.EncodeToString(sum[:])})
	}
}

func TestBadBackupsAreRefusedAndLeaveNothing(t *testing.T) {
	in := newInstall(t)
	in.fill()
	good := in.backup(Manual, 1).File
	whole, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	damaged := func(data []byte) string {
		name := filepath.Join(t.TempDir(), "damaged.zip")
		write(t, name, string(data))
		return name
	}
	flipped := bytes.Clone(whole)
	flipped[60] ^= 0xff

	cases := map[string]string{
		"cut short":        damaged(whole[:len(whole)/2]),
		"one byte flipped": damaged(flipped),
		"not a zip":        damaged([]byte("hello")),
		"no manifest":      rewrite(t, good, func(m *Manifest, _ map[string][]byte) { m.Format = -1 }),
		"newer format":     rewrite(t, good, func(m *Manifest, _ map[string][]byte) { m.Format = 2 }),
		"newer database":   rewrite(t, good, func(m *Manifest, _ map[string][]byte) { m.Schema = 999 }),
		"wrong install":    rewrite(t, good, func(m *Manifest, _ map[string][]byte) { m.InstallID = strings.Repeat("0", 32) }),
		"changed file": rewrite(t, good, func(_ *Manifest, c map[string][]byte) {
			c["pages/a/b/deep.md"] = bytes.Replace(c["pages/a/b/deep.md"], []byte("two"), []byte("2!!"), 1)
		}),
		"longer file":  rewrite(t, good, func(_ *Manifest, c map[string][]byte) { c["config.json"] = append(c["config.json"], ' ') }),
		"missing file": rewrite(t, good, func(_ *Manifest, c map[string][]byte) { delete(c, "pages/edited.md") }),
		"extra file":   rewrite(t, good, func(_ *Manifest, c map[string][]byte) { c["pages/extra.md"] = []byte("x") }),
		"no database": rewrite(t, good, func(m *Manifest, c map[string][]byte) {
			delete(c, "fipni.db")
			m.Files = slices.DeleteFunc(m.Files, func(f FileEntry) bool { return f.Name == "fipni.db" })
		}),
		// Before the rename the database was "fifi.db": one backup may not hold both.
		"two databases": rewrite(t, good, func(m *Manifest, c map[string][]byte) {
			add("fifi.db", string(c["fipni.db"]))(m, c)
		}),
		"climbs out":     rewrite(t, good, add("pages/../../escaped", "x")),
		"starts outside": rewrite(t, good, add("../escaped", "x")),
		"full path":      rewrite(t, good, add("/tmp/fipni-escaped", "x")),
		"backslashes":    rewrite(t, good, add(`pages\..\..\escaped`, "x")),
		"plants a token": rewrite(t, good, add("token", "chosen-by-someone-else")),
		// A restored folder's unlock key would decide who can read restored
		// secrets: it only ever comes from "fipni secrets recover".
		"plants an unlock key": rewrite(t, good, add("secrets.key", "AGE-SECRET-KEY-1CHOSENBYSOMEONEELSE")),
		"unknown folder":       rewrite(t, good, add("elsewhere/x", "x")),
	}
	for name, file := range cases {
		parent := t.TempDir()
		target := filepath.Join(parent, "restored")
		if _, _, err := Restore(file, target); !errors.Is(err, ErrBad) {
			t.Errorf("%s: error = %v, want ErrBad", name, err)
		}
		if left, _ := os.ReadDir(parent); len(left) != 0 {
			t.Errorf("%s: something was left behind: %v", name, left)
		}
	}
	if _, _, err := Restore(good, filepath.Join(t.TempDir(), "restored")); err != nil {
		t.Errorf("the unchanged backup must restore: %v", err)
	}
}

func TestRestoreNeverWritesOverAnything(t *testing.T) {
	in := newInstall(t)
	in.fill()
	made := in.backup(Manual, 1)
	before := files(t, in.data)

	in.s.Close()
	busy, plainFile := t.TempDir(), filepath.Join(t.TempDir(), "a-file")
	write(t, filepath.Join(busy, "keep-me"), "precious")
	write(t, plainFile, "precious")
	for _, target := range []string{in.data, busy, plainFile} {
		if _, _, err := Restore(made.File, target); !errors.Is(err, ErrNotEmpty) {
			t.Errorf("%s: %v", target, err)
		}
	}
	for name, content := range before {
		if files(t, in.data)[name] != content {
			t.Errorf("%s changed", name)
		}
	}
	for _, name := range []string{filepath.Join(busy, "keep-me"), plainFile} {
		if data, _ := os.ReadFile(name); string(data) != "precious" {
			t.Errorf("%s changed", name)
		}
	}
	if _, _, err := Restore(made.File, t.TempDir()); err != nil {
		t.Errorf("an empty folder is fine: %v", err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func TestOldAutomaticBackupsAreRemoved(t *testing.T) {
	in := newInstall(t)
	in.fill()
	other := newInstall(t) // another install sharing the backup folder
	other.dir, other.clock = in.dir, in.clock.Add(-1000*time.Hour)
	other.fill()
	theirs := other.backup(Auto, 1).File
	mine := in.backup(Manual, 1).File
	write(t, filepath.Join(in.dir, "holiday-photos.zip"), "not Fipni's")
	// Named like one of ours, but not readable as one.
	impostor := filepath.Join(in.dir, "fipni-"+in.s.InstallID()[:8]+"-20200101T000000.000Z-auto.zip")
	write(t, impostor, "damaged")

	var autos []string
	for range 5 {
		autos = append(autos, in.backup(Auto, 3).File)
	}
	for i, file := range autos {
		if want := i >= 2; exists(file) != want {
			t.Errorf("automatic backup %d: exists=%v, want %v", i, exists(file), want)
		}
	}
	for _, kept := range []string{theirs, mine, impostor, filepath.Join(in.dir, "holiday-photos.zip")} {
		if !exists(kept) {
			t.Errorf("%s was removed", filepath.Base(kept))
		}
	}
	// Even with keep = 1, the new one stays; manual ones never count.
	last := in.backup(Auto, 1)
	if !exists(last.File) || len(last.Removed) != 3 || !exists(mine) {
		t.Errorf("keep 1: %+v", last)
	}
	if r := in.backup(Manual, 1); len(r.Removed) != 0 {
		t.Errorf("a manual backup removed %v", r.Removed)
	}
}

// An install that was wiped and started again must not push out the backups of
// what was lost.
func TestAFreshInstallKeepsTheOldBackups(t *testing.T) {
	in := newInstall(t)
	in.fill()
	old := []string{in.backup(Auto, 2).File, in.backup(Auto, 2).File}
	in.s.Close()
	os.RemoveAll(in.data)
	in.open()
	if _, err := in.s.Create("new", "T", "", nil, store.Author{}); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		in.backup(Auto, 2)
	}
	for _, file := range old {
		if !exists(file) {
			t.Errorf("%s was removed", filepath.Base(file))
		}
	}
}

func TestNothingIsRemovedWhileTheDataHasProblems(t *testing.T) {
	in := newInstall(t)
	in.fill()
	first := in.backup(Auto, 1).File
	if err := os.Remove(filepath.Join(in.data, "pages", "edited.md")); err != nil {
		t.Fatal(err)
	}
	r := in.backup(Auto, 1)
	if r.Problems == 0 || len(r.Removed) != 0 || !exists(first) {
		t.Errorf("%+v; first still there: %v", r, exists(first))
	}
	// The backup of damaged data still restores, and says what is wrong.
	_, problems, err := Restore(r.File, filepath.Join(t.TempDir(), "r"))
	if err != nil || len(problems) == 0 {
		t.Errorf("restore: %v, %v", problems, err)
	}
}

func TestBackupFolderMustBeOutside(t *testing.T) {
	in := newInstall(t)
	in.fill()
	bad := []string{in.data, filepath.Join(in.data, "backups"), filepath.Join(in.data, "pages", "x", "y")}
	if runtime.GOOS != "windows" {
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(in.data, link); err != nil {
			t.Fatal(err)
		}
		bad = append(bad, filepath.Join(link, "backups"))
	}
	for _, dir := range bad {
		o := in.options(Manual, 1)
		o.Dir = dir
		if _, err := Create(in.s, o); err == nil {
			t.Errorf("%s was accepted", dir)
		}
		if _, err := Export(in.s, in.data, filepath.Join(dir, "export"), in.clock); err == nil {
			t.Errorf("export into %s was accepted", dir)
		}
	}
	if inside, err := Inside(in.data+"-backups", in.data); err != nil || inside {
		t.Errorf("the default folder is next to the data, not inside: %v, %v", inside, err)
	}
}

func TestOnlyAbandonedPartialFilesAreCleared(t *testing.T) {
	in := newInstall(t)
	in.fill()
	old, recent := filepath.Join(in.dir, "fipni-1.partial"), filepath.Join(in.dir, "fipni-2.partial")
	write(t, old, "x")
	write(t, recent, "x")
	in.clock = time.Now()
	if err := os.Chtimes(old, in.clock.Add(-48*time.Hour), in.clock.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	in.backup(Manual, 1)
	if exists(old) || !exists(recent) {
		t.Errorf("left: %v", names(t, in.dir))
	}
}

func TestSchedule(t *testing.T) {
	in := newInstall(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Scheduler{Store: in.s, Every: 24 * time.Hour, Log: quiet, Options: in.options("", 10)}
	count := func() int {
		all, err := ListAll(in.dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	step := func(pass time.Duration, want int, why string) {
		t.Helper()
		in.clock = in.clock.Add(pass)
		s.RunDue()
		if got := count(); got != want {
			t.Errorf("%s: %d backups, want %d", why, got, want)
		}
	}
	step(0, 0, "an empty install")
	in.fill()
	step(time.Minute, 1, "the first one is due at once")
	step(23*time.Hour, 1, "not yet")
	step(time.Hour, 2, "a day later")
	in.backup(Manual, 10)
	step(24*time.Hour, 4, "a manual backup does not delay the schedule")
	step(-100*24*time.Hour, 5, "a clock set back must not stop backups")

	s.Every = 0
	step(1000*24*time.Hour, 5, "off")

	// After a failure it waits, then tries again.
	s.Every = time.Hour
	blocker := filepath.Join(t.TempDir(), "a-file")
	write(t, blocker, "")
	good := s.Options.Dir
	s.Options.Dir = filepath.Join(blocker, "impossible")
	step(2*time.Hour, 5, "fails")
	s.Options.Dir = good
	step(time.Minute, 5, "still waiting after the failure")
	step(retryAfter, 6, "tries again")
}

func TestRequestedBackup(t *testing.T) {
	in := newInstall(t)
	in.fill()
	o := in.options("", 5)
	o.Now = time.Now
	if _, err := Request(context.Background(), in.data, 300*time.Millisecond); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("nobody serving: %v", err)
	}
	if left := names(t, filepath.Join(in.data, requestDir)); len(left) != 0 {
		t.Errorf("request left behind: %v", left)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	scheduler := &Scheduler{Store: in.s, Options: o, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	go func() { scheduler.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	time.Sleep(100 * time.Millisecond) // past the clearing of old requests

	r, err := Request(context.Background(), in.data, 5*time.Second)
	if err != nil || !strings.HasSuffix(r.File, "-manual.zip") || !exists(r.File) {
		t.Fatalf("%+v, %v", r, err)
	}
	if left := names(t, filepath.Join(in.data, requestDir)); len(left) != 0 {
		t.Errorf("files left behind: %v", left)
	}
}

func TestExport(t *testing.T) {
	in := newInstall(t)
	in.fill()
	write(t, filepath.Join(in.data, "pages", "a", "b", "deep.md"), "changed outside")

	folder := filepath.Join(t.TempDir(), "out")
	got, err := Export(in.s, in.data, folder, in.clock)
	if err != nil || got.Pages != 2 || len(got.Skipped) != 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	exported := files(t, folder)
	if len(exported) != 2 {
		t.Errorf("only pages in use belong in an export: %v", slices.Collect(mapKeys(exported)))
	}
	if page := exported["a/b/deep.md"]; !strings.HasSuffix(page, "---\nversion two\n") || !strings.Contains(page, "title: Deep ñ") {
		t.Errorf("exported page: %q", page)
	}

	zipped := filepath.Join(t.TempDir(), "out.zip")
	if _, err := Export(in.s, in.data, zipped, in.clock); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(zipped)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if len(archive.File) != 2 {
		t.Errorf("%d files in the zip", len(archive.File))
	}
	for _, again := range []string{folder, zipped} {
		if _, err := Export(in.s, in.data, again, in.clock); !errors.Is(err, ErrNotEmpty) {
			t.Errorf("exporting over %s: %v", filepath.Base(again), err)
		}
	}
}

func TestExportSkipsDamagedCopiesAndSaysSo(t *testing.T) {
	in := newInstall(t)
	p, err := in.s.Create("p", "T", "x", nil, store.Author{})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(in.data, "revisions", p.ID, "1.md"), "damaged")
	got, err := Export(in.s, in.data, filepath.Join(t.TempDir(), "out"), in.clock)
	if err != nil || got.Pages != 0 || !slices.Equal(got.Skipped, []string{"p"}) {
		t.Errorf("%+v, %v", got, err)
	}
}

// "fipni backup" can arrive while the server is still starting.
func TestRequestMadeWhileTheServerStarts(t *testing.T) {
	in := newInstall(t)
	in.fill()
	o := in.options("", 5)
	o.Now = time.Now
	wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	answered := make(chan error, 1)
	go func() {
		_, err := Request(wait, in.data, 3*time.Second)
		answered <- err
	}()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		if found, _ := filepath.Glob(filepath.Join(in.data, requestDir, "*"+requestSuffix)); len(found) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no request appeared")
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	s := &Scheduler{Store: in.s, Options: o, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	go func() { s.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	if err := <-answered; err != nil {
		t.Errorf("the early request was lost: %v", err)
	}
}

// Another install's backups in the same folder must not change what happens to
// ours: not our schedule, and not how many of ours are kept.
func TestOtherInstallsDoNotCount(t *testing.T) {
	in := newInstall(t)
	in.fill()
	other := newInstall(t)
	other.dir = in.dir
	other.fill()

	var mine []string
	for range 3 {
		mine = append(mine, in.backup(Auto, 3).File)
	}
	other.clock = in.clock.Add(time.Minute)
	for range 3 {
		other.backup(Auto, 10) // all newer than ours
	}

	in.clock = other.clock.Add(time.Minute)
	s := &Scheduler{Store: in.s, Every: 100 * time.Hour, Options: in.options("", 3)}
	if due, err := s.due(s.Every); err != nil || due {
		t.Errorf("our own backups are recent: due=%v, %v", due, err)
	}
	s.Every = 3 * time.Hour // ours are now older than this; theirs are not
	in.clock = other.clock.Add(time.Minute)
	if due, err := s.due(s.Every); err != nil || !due {
		t.Errorf("their recent backup must not delay ours: due=%v, %v", due, err)
	}

	in.clock = other.clock
	in.backup(Auto, 3)
	for i, file := range mine {
		if want := i >= 1; exists(file) != want {
			t.Errorf("our backup %d: exists=%v, want %v", i, exists(file), want)
		}
	}
}

// File names carry only the start of the install ID. The full ID inside the
// backup is checked before anything is removed.
func TestAMatchingNameIsNotEnoughToRemove(t *testing.T) {
	in := newInstall(t)
	in.fill()
	other := newInstall(t)
	other.fill()
	theirs := other.backup(Auto, 1).File
	lookalike := filepath.Join(in.dir, "fipni-"+in.s.InstallID()[:8]+"-20200101T000000.000Z-auto.zip")
	data, err := os.ReadFile(theirs)
	if err != nil {
		t.Fatal(err)
	}
	write(t, lookalike, string(data))
	for range 3 {
		in.backup(Auto, 1)
	}
	if !exists(lookalike) {
		t.Error("another install's backup was removed because of its name")
	}
}

// Backups made before the program was renamed from Fifi start "fifi-". They
// are still listed, and the automatic ones are still removed in turn.
func TestBackupsFromBeforeTheRenameStillCount(t *testing.T) {
	in := newInstall(t)
	in.fill()
	made := in.backup(Auto, 10).File
	old := filepath.Join(in.dir, "fifi-"+strings.TrimPrefix(filepath.Base(made), "fipni-"))
	if err := os.Rename(made, old); err != nil {
		t.Fatal(err)
	}
	list, err := List(in.dir, in.s.InstallID())
	if err != nil || len(list) != 1 || list[0].File != old || list[0].Kind != Auto {
		t.Fatalf("listed: %+v %v", list, err)
	}
	if r := in.backup(Auto, 1); exists(old) || len(r.Removed) != 1 {
		t.Errorf("the old automatic backup was not removed: %+v", r)
	}
}

// A backup made before the rename holds its database as "fifi.db". It is still
// checked and restored, and the database comes back as "fipni.db".
func TestBackupFromBeforeTheRenameRestores(t *testing.T) {
	in := newInstall(t)
	in.fill()
	want := describe(t, in.s)
	old := rewrite(t, in.backup(Manual, 1).File, func(m *Manifest, c map[string][]byte) {
		c["fifi.db"] = c["fipni.db"]
		delete(c, "fipni.db")
		for i := range m.Files {
			if m.Files[i].Name == "fipni.db" {
				m.Files[i].Name = "fifi.db"
			}
		}
	})
	if _, err := Verify(old); err != nil {
		t.Fatalf("verify: %v", err)
	}
	target := filepath.Join(t.TempDir(), "restored")
	if _, problems, err := Restore(old, target); err != nil || len(problems) != 0 {
		t.Fatalf("restore: %v %v", problems, err)
	}
	if exists(filepath.Join(target, "fifi.db")) || !exists(filepath.Join(target, store.DatabaseName)) {
		t.Errorf("restored: %v, want the database as %s", names(t, target), store.DatabaseName)
	}
	s, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := describe(t, s); got != want {
		t.Errorf("database differs:\n got %s\nwant %s", got, want)
	}
}

// A key revoked after a backup was made must stay dead after restoring it.
func TestRestoreBringsBackNoKeys(t *testing.T) {
	in := newInstall(t)
	in.fill()
	later := time.Now().Add(time.Hour)
	if err := errors.Join(
		in.s.SaveInvite("bot", "code-hash", later, false, "pages-read,pages-write", "person"),
		in.s.SaveInvite("waiting", "open-code-hash", later, false, "pages-read,pages-write", "person"),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.Redeem("code-hash", "key-hash"); err != nil {
		t.Fatal(err)
	}
	made := in.backup(Manual, 1)
	if _, err := in.s.Revoke("bot"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "restored")
	if _, _, err := Restore(made.File, target); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if name, err := s.AgentByKey("key-hash"); err == nil {
		t.Errorf("%s got its revoked key back", name)
	}
	if name, err := s.Redeem("open-code-hash", "another"); err == nil {
		t.Errorf("%s's old invite still works", name)
	}
	if ok, err := s.ActiveAgent("bot"); err != nil || !ok {
		t.Errorf("the agent itself should still be known: %v %v", ok, err)
	}
}

// A backup from before pages were cut into chunks restores and upgrades: its
// pages are all there, and wait to be done again.
func TestRestoreFromBeforeChunks(t *testing.T) {
	in := newInstall(t)
	page, err := in.s.Create("long", "Long", strings.Repeat("Words about the nightly backup.\n", 1000), nil, store.Author{})
	if err != nil {
		t.Fatal(err)
	}
	// The layout before migration 18, with the numbers it had.
	old, err := os.ReadFile("../store/migrations/0015_ai.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(in.data, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; DROP TABLE ai_vectors; " + string(old) + "; PRAGMA user_version = 17")
	if err == nil {
		_, err = db.Exec("INSERT INTO ai_vectors VALUES (?, ?, 'm', x'0000803f', 16000, 32006, 1)", page.ID, page.Hash)
	}
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	made := in.backup(Manual, 1)
	target := filepath.Join(t.TempDir(), "restored")
	if _, _, err := Restore(made.File, target); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	waiting, err := s.AIWaiting("m", 10)
	if err != nil || len(waiting) != 1 || waiting[0].ID != page.ID {
		t.Errorf("waiting after the restore: %+v, %v", waiting, err)
	}
	if got, err := s.Get("long"); err != nil || got.Content != page.Content {
		t.Errorf("the page after the restore: %v", err)
	}
	v := store.AIVector{PageID: page.ID, Hash: page.Hash, Model: "m", Numbers: []float32{1}, Chunks: []store.AIChunk{{End: 5, Numbers: []float32{1}}}}
	if err := s.SaveAIVector(v); err != nil {
		t.Errorf("saving after the restore: %v", err)
	}
}

// A restore ends every web page login, as it ends every key: a login link
// from before the backup, used or not, works no more, nor does a browser
// session, and the restore's log line says so.
func TestRestoreEndsWebLogins(t *testing.T) {
	in := newInstall(t)
	in.fill()
	soon := time.Now().Add(10 * time.Minute)
	if err := errors.Join(
		in.s.SaveLoginCode("used-code-hash", soon),
		in.s.UseLoginCode("used-code-hash", store.NewSession{TokenHash: "old-session-hash", Expires: time.Now().Add(12 * time.Hour)}),
		in.s.SaveLoginCode("later-code-hash", soon),
		in.s.SaveLoginCode("unused-code-hash", soon),
	); err != nil {
		t.Fatal(err)
	}
	made := in.backup(Manual, 1)
	// Used after the backup was made: the backup still holds it as unused.
	if err := in.s.UseLoginCode("later-code-hash", store.NewSession{TokenHash: "later-session-hash", Expires: time.Now().Add(12 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "restored")
	if _, _, err := Restore(made.File, target); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, code := range []string{"later-code-hash", "unused-code-hash"} {
		if err := s.UseLoginCode(code, store.NewSession{TokenHash: "session-from-" + code, Expires: time.Now().Add(12 * time.Hour)}); !errors.Is(err, store.ErrBadLogin) {
			t.Errorf("login link %s after the restore: %v, want refused", code, err)
		}
	}
	for _, session := range []string{"old-session-hash", "later-session-hash", "session-from-later-code-hash", "session-from-unused-code-hash"} {
		if ok, err := s.ValidSession(session); err != nil || ok {
			t.Errorf("browser session %s after the restore: valid %v, %v", session, ok, err)
		}
	}
	entries, err := s.Activity("", 1)
	if err != nil || len(entries) != 1 || entries[0].Action != "restore" || !strings.Contains(entries[0].Detail, "web page logins") {
		t.Errorf("the restore's log line: %+v %v", entries, err)
	}
	// A new link still works.
	if err := s.SaveLoginCode("fresh-code-hash", soon); err != nil {
		t.Fatal(err)
	}
	if err := s.UseLoginCode("fresh-code-hash", store.NewSession{TokenHash: "fresh-session-hash", Expires: time.Now().Add(12 * time.Hour)}); err != nil {
		t.Errorf("a new link after the restore: %v", err)
	}
	if ok, err := s.ValidSession("fresh-session-hash"); err != nil || !ok {
		t.Errorf("a new session after the restore: %v %v", ok, err)
	}
}

// The to-do list and the rule packs are kept by a restore, as they were:
// unlike keys and approvals, neither lets anybody do anything.
func TestRestoreKeepsTodosAndRules(t *testing.T) {
	in := newInstall(t)
	in.fill()
	if _, err := in.s.SetRulePack("house", "# House\n- be brief\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.UseRules("house", "bot"); err != nil {
		t.Fatal(err)
	}
	todo, err := in.s.AddTodo(store.Todo{Title: "Write the restore section", For: "bot", CreatedBy: "alice"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	todo, err = in.s.ChangeTodo(store.TodoChange{ID: todo.ID, Version: 1, State: store.TodoTaken, TakenBy: "bot", By: "bot", Action: "todo_take"})
	if err != nil {
		t.Fatal(err)
	}
	made := in.backup(Manual, 1)
	target := filepath.Join(t.TempDir(), "restored")
	if _, _, err := Restore(made.File, target); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Todo(todo.ID)
	if err != nil || got.Title != todo.Title || got.State != store.TodoTaken || got.TakenBy != "bot" || got.Version != todo.Version {
		t.Errorf("after restore: %+v %v", got, err)
	}
	if p, err := s.RulePack("house"); err != nil || p.Text != "# House\n- be brief\n" {
		t.Errorf("rule pack after restore: %+v %v", p, err)
	}
	if uses, err := s.RuleUses(); err != nil || len(uses) != 1 || uses[0].Agent != "bot" {
		t.Errorf("rule uses after restore: %+v %v", uses, err)
	}
}

// The request route also carries a person's other requests, such as undo.
func TestOtherRequests(t *testing.T) {
	in := newInstall(t)
	o := in.options("", 5)
	o.Now = time.Now
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	scheduler := &Scheduler{Store: in.s, Options: o, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Handlers: map[string]func([]byte) ([]byte, error){
			"echo": func(data []byte) ([]byte, error) { return data, nil },
			"fail": func([]byte) ([]byte, error) { return nil, errors.New("it went wrong") },
		}}
	go func() { scheduler.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	time.Sleep(100 * time.Millisecond)

	got, err := Ask(context.Background(), in.data, "echo", []byte(`{"agent":"bob"}`), 5*time.Second)
	if err != nil || string(got) != `{"agent":"bob"}` {
		t.Errorf("echo: %s %v", got, err)
	}
	if _, err := Ask(context.Background(), in.data, "fail", []byte(`{}`), 5*time.Second); err == nil || err.Error() != "it went wrong" {
		t.Errorf("fail: %v", err)
	}
	if _, err := Ask(context.Background(), in.data, "unknown", []byte(`{}`), 5*time.Second); err == nil ||
		!strings.Contains(err.Error(), `does not know requests of kind "unknown"`) {
		t.Errorf("unknown kind: %v", err)
	}
	// An empty request is still a backup.
	if r, err := Request(context.Background(), in.data, 5*time.Second); err != nil || !exists(r.File) {
		t.Errorf("backup: %+v %v", r, err)
	}
	// A request too large to be one of ours is refused, not read.
	//
	// It is sent the way Ask sends one. It is written under another name and
	// then renamed: written in place, the scheduler could find it still
	// empty, and an empty request asks for a backup. And the test waits for the
	// answer, not for the request to go: the scheduler removes a request to
	// claim it, and writes the answer after that.
	asking := filepath.Join(in.data, requestDir, "big"+askingSuffix)
	write(t, asking, strings.Repeat("x", maxRequestBytes+1))
	if err := os.Rename(asking, filepath.Join(in.data, requestDir, "big"+requestSuffix)); err != nil {
		t.Fatal(err)
	}
	result := filepath.Join(in.data, requestDir, "big"+resultSuffix)
	// On Windows the answer can be busy for an instant after it appears, so
	// the test waits until it reads, as Ask does.
	deadline := time.Now().Add(5 * time.Second)
	answer, err := os.ReadFile(result)
	for (errors.Is(err, fs.ErrNotExist) || busy(err)) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		answer, err = os.ReadFile(result)
	}
	if err != nil || !strings.Contains(string(answer), "not a small, ordinary file") {
		t.Errorf("big request: %s %v", answer, err)
	}
	if left := names(t, filepath.Join(in.data, requestDir)); !slices.Equal(left, []string{"big" + resultSuffix}) {
		t.Errorf("files left behind: %v", left)
	}
}

// Every backup attempt is recorded for the health page, the failed ones too
// (open question 11: before, those showed only in the log).
func TestEveryBackupIsRecorded(t *testing.T) {
	in := newInstall(t)
	made := in.backup(Manual, 1)
	h, err := in.s.Health()
	if err != nil {
		t.Fatal(err)
	}
	want := store.BackupResult{At: in.clock, Kind: Manual, File: made.File}
	if h.Backup == nil || *h.Backup != want || h.GoodBackup == nil || *h.GoodBackup != want {
		t.Fatalf("after a backup: %+v", h)
	}

	// A backup folder inside the data folder is refused: a real failure.
	in.clock = in.clock.Add(time.Hour)
	o := in.options(Auto, 1)
	o.Dir = filepath.Join(in.data, "backups")
	if _, err := Create(in.s, o); err == nil {
		t.Fatal("a backup inside the data folder was made")
	}
	if h, err = in.s.Health(); err != nil {
		t.Fatal(err)
	}
	if h.Backup == nil || !h.Backup.At.Equal(in.clock) || h.Backup.Kind != Auto || h.Backup.File != "" ||
		!strings.Contains(h.Backup.Error, "inside the data folder") || h.GoodBackup == nil || *h.GoodBackup != want {
		t.Errorf("after a failed backup: %+v", h)
	}
}

// A page's sources come back from a backup with their quotes (M14).
func TestRestoreKeepsQuotes(t *testing.T) {
	in := newInstall(t)
	given := []store.Source{{From: "/backups/times", Checked: "2026-01-01", Quote: "It runs at \"03:00\"."}}
	made, err := in.s.Create("p", "T", "one", nil, store.Author{Sources: given})
	if err != nil {
		t.Fatal(err)
	}
	none := []store.Source{}
	if _, err := in.s.Update("p", 1, store.Change{Sources: &none}); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.Update("p", 2, store.Change{Sources: &given}); err != nil {
		t.Fatal(err)
	}
	r := in.backup("manual", 7)
	fresh := filepath.Join(t.TempDir(), "data")
	if _, problems, err := Restore(r.File, fresh); err != nil || len(problems) != 0 {
		t.Fatal(problems, err)
	}
	s, err := store.Open(fresh)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.Get("p"); err != nil || !slices.Equal(got.Sources, given) {
		t.Errorf("the page: %+v, %v", got.Sources, err)
	}
	if old, err := s.Revision(made.ID, 1); err != nil || !slices.Equal(old.Sources, given) {
		t.Errorf("its first version: %+v, %v", old.Sources, err)
	}
}
