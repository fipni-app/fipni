package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

func newStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func create(t *testing.T, s *store.Store, path, title, content string) store.Page {
	t.Helper()
	p, err := s.Create(path, title, content, nil, store.Author{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// safeBuffer collects log lines from the worker's goroutine.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func worker(t *testing.T, f *fake, s *store.Store) (*Worker, *safeBuffer) {
	t.Helper()
	logs := &safeBuffer{}
	return &Worker{Client: client(t, f.server.URL, "m"), Pages: s, Log: slog.New(slog.NewTextHandler(logs, nil))}, logs
}

func state(t *testing.T, s *store.Store) store.AIState {
	t.Helper()
	st, err := s.AIState("m")
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// Waiting pages are sent once, as title and text; then nothing is sent until
// a page changes, and only that page is sent again.
func TestWorkerSendsWaitingPages(t *testing.T) {
	f := newFake(t)
	s, _ := newStore(t)
	create(t, s, "a", "Backups", "The nightly copy.")
	create(t, s, "b", "Pancakes", "Flour and eggs.")
	w, _ := worker(t, f, s)
	ctx := context.Background()

	if more, err := w.Once(ctx); err != nil || more {
		t.Fatalf("once: %v %v", more, err)
	}
	sent := f.sent()
	if len(sent) != 1 || !slicesHaveSame(sent[0].input, []string{"Backups\n\nThe nightly copy.", "Pancakes\n\nFlour and eggs."}) {
		t.Fatalf("sent: %+v", sent)
	}
	if st := state(t, s); st.Done != 2 || st.Waiting != 0 || st.Chunks != 2 || st.Characters != 26+25 {
		t.Errorf("state: %+v", st)
	}
	if st := w.Status(); st.Sent != 2 || st.LastSent.IsZero() {
		t.Errorf("status: %+v", st)
	}

	if _, err := w.Once(ctx); err != nil || len(f.sent()) != 1 {
		t.Errorf("nothing waiting, but %d requests (%v)", len(f.sent()), err)
	}
	content := "Flour, eggs and milk."
	if _, err := s.Update("b", 1, store.Change{Content: &content}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if sent := f.sent(); len(sent) != 2 || strings.Join(sent[1].input, "|") != "Pancakes\n\nFlour, eggs and milk." {
		t.Errorf("after a change: %+v", sent)
	}
	if st := w.Status(); st.Sent != 3 {
		t.Errorf("status after a change: %+v", st)
	}
}

func slicesHaveSame(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range b {
		if !strings.Contains("\x00"+strings.Join(a, "\x00")+"\x00", "\x00"+x+"\x00") {
			return false
		}
	}
	return true
}

// A long page is sent whole, in chunks, and its row stands for all of them:
// each chunk's numbers are kept with its own place in the page, and the page's
// own numbers are their average.
func TestWorkerSendsLongPagesInChunks(t *testing.T) {
	f := newFake(t)
	s, dir := newStore(t)
	var content strings.Builder
	for i := range 700 {
		fmt.Fprintf(&content, "Line %d about the nightly backup.\n", i)
	}
	content.WriteString("The very last words: xylophone, piñata.")
	long := create(t, s, "long", "Long", content.String())
	// Two long pages, so that in whatever order they go, one comes before
	// another page: each page must get its own numbers.
	long2 := create(t, s, "long2", "Long too", strings.Repeat("Something else entirely.\n", 600))
	short := create(t, s, "short", "Short", "a few words")
	w, _ := worker(t, f, s)
	if more, err := w.Once(context.Background()); err != nil || more {
		t.Fatal(more, err)
	}
	want, want2 := Chunks("Long", long.Content), Chunks("Long too", long2.Content)
	sent := f.sent()[0].input
	if len(want) < 5 || len(want2) < 3 || len(sent) != len(want)+len(want2)+1 || !strings.Contains(strings.Join(sent, "\n"), "xylophone") {
		t.Fatalf("%d chunks, %d texts sent", len(want), len(sent))
	}
	st := state(t, s)
	if total := utf8.RuneCountInString(long.Content) + len("Long\n\n") + len("Long too\n\n"+long2.Content) + len("Short\n\na few words"); st.Done != 3 || st.Chunks != len(sent) || st.Characters != total {
		t.Errorf("state: %+v, want %d chunks and %d characters", st, len(sent), total)
	}

	whole := map[string][]float32{} // each page's own numbers, by its ID
	for id, want := range map[string][]Chunk{long.ID: want, long2.ID: want2} {
		kept := keptChunks(t, dir, id)
		if len(kept) != len(want) {
			t.Fatalf("%d chunks kept of %d", len(kept), len(want))
		}
		var lists [][]float32
		for i, c := range want {
			numbers, _ := unit(numbersFor(c.Text))
			lists = append(lists, numbers)
			if k := kept[i]; k.Start != c.Start || k.End != c.End || k.HeadingAt != c.HeadingAt || !slices.Equal(k.Numbers, numbers) {
				t.Errorf("chunk %d kept as %+v, want %d to %d with %v", i, k, c.Start, c.End, numbers)
			}
		}
		whole[id] = average(lists)
	}
	whole[short.ID], _ = unit(numbersFor("Short\n\na few words")) // one chunk: exactly its numbers
	for _, v := range vectors(t, s) {
		if !slices.Equal(v.Numbers, whole[v.PageID]) {
			t.Errorf("%s: numbers %v, want %v", v.Path, v.Numbers, whole[v.PageID])
		}
	}
}

func vectors(t *testing.T, s *store.Store) []store.AIVector {
	t.Helper()
	all, err := s.AIVectors("m")
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// keptChunks reads a page's chunks straight from the database file.
func keptChunks(t *testing.T, dir, id string) []store.AIChunk {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT start_at, end_at, heading_at, numbers FROM ai_chunks WHERE page_id = ? ORDER BY chunk_index", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []store.AIChunk
	for rows.Next() {
		var c store.AIChunk
		var blob []byte
		if err := rows.Scan(&c.Start, &c.End, &c.HeadingAt, &blob); err != nil {
			t.Fatal(err)
		}
		for ; len(blob) >= 4; blob = blob[4:] {
			c.Numbers = append(c.Numbers, math.Float32frombits(binary.LittleEndian.Uint32(blob)))
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A change to one page sends that page again, all of it, and no other.
func TestWorkerSendsOnlyTheChangedPageAgain(t *testing.T) {
	f := newFake(t)
	s, dir := newStore(t)
	long := create(t, s, "long", "Long", strings.Repeat("Words about the nightly backup.\n", 500))
	create(t, s, "other", "Other", strings.Repeat("Something else.\n", 1000))
	w, _ := worker(t, f, s)
	if _, err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(keptChunks(t, dir, long.ID)); n < 4 {
		t.Fatalf("%d chunks", n)
	}
	content := "Now short."
	if _, err := s.Update("long", 1, store.Change{Content: &content}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sent := f.sent(); len(sent) != 2 || !slices.Equal(sent[1].input, []string{"Long\n\nNow short."}) {
		t.Errorf("after the change: %d requests, the last %q", len(sent), sent[len(sent)-1].input)
	}
	if n := len(keptChunks(t, dir, long.ID)); n != 1 {
		t.Errorf("%d chunks kept of a page that has 1 now", n)
	}
}

// A batch counts chunks, not pages: it is full once it has MaxBatch of them.
// A page is never split over two batches, and one with more chunks than a
// request takes goes in several requests, and is saved when all are back.
func TestWorkerBatchesCountChunks(t *testing.T) {
	f := newFake(t)
	s, dir := newStore(t)
	ids := []string{}
	content := strings.Repeat("Words about the nightly backup.\n", 3200) // under 32 chunks
	for _, path := range []string{"a", "b", "c", "d"} {
		ids = append(ids, create(t, s, path, "Page", content).ID)
	}
	per := len(Chunks("Page", content))
	if per < 22 || per > 31 {
		t.Fatalf("%d chunks a page: this test needs three pages to a batch", per)
	}
	w, _ := worker(t, f, s)
	if more, err := w.Once(context.Background()); err != nil || !more {
		t.Fatalf("a full batch: more %v, %v", more, err)
	}
	if st := state(t, s); st.Done != 3 || st.Chunks != 3*per || len(f.sent()) != 2 || len(f.sent()[0].input) != MaxBatch {
		t.Errorf("after one batch: %+v, %d requests", st, len(f.sent()))
	}
	if more, err := w.Once(context.Background()); err != nil || more {
		t.Fatalf("the last page: more %v, %v", more, err)
	}
	for _, id := range ids {
		if n := len(keptChunks(t, dir, id)); n != per {
			t.Errorf("%d chunks kept of %d", n, per)
		}
	}

	// The second of a page's two requests fails: nothing of it is kept.
	s2, dir2 := newStore(t)
	big := create(t, s2, "big", "Big", strings.Repeat(content, 3))
	requests := 0
	f.answer = func(w http.ResponseWriter, model string, input []string) {
		if requests++; requests == 2 {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		writeAnswer(w, model, input, nil)
	}
	w2, _ := worker(t, f, s2)
	if _, err := w2.Once(context.Background()); err == nil || requests != 2 {
		t.Fatalf("%d requests, %v", requests, err)
	}
	if st := state(t, s2); st.Done != 0 || st.Waiting != 1 || len(keptChunks(t, dir2, big.ID)) != 0 {
		t.Errorf("after a failure half way: %+v", st)
	}
}

// The AI tables hold no words of a page, so "fipni redact" leaves none there,
// also if the helper never runs again; and a redacted page waits to be sent
// again.
func TestNoPageTextIsKept(t *testing.T) {
	f := newFake(t)
	s, dir := newStore(t)
	content := "# Xylophone\n\n" + strings.Repeat("The word is xylophone.\n", 600)
	page := create(t, s, "notes/p", "Xylophone", content)
	w, _ := worker(t, f, s)
	if _, err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for table, columns := range map[string]string{
		"ai_vectors": "page_id || '|' || hash || '|' || model || '|' || cast(numbers AS TEXT) || '|' || chunks || '|' || characters || '|' || made",
		"ai_chunks":  "page_id || '|' || chunk_index || '|' || start_at || '|' || end_at || '|' || heading_at || '|' || cast(numbers AS TEXT)",
	} {
		// A column added later must be looked at too.
		var have int
		if err := db.QueryRow("SELECT count(*) FROM pragma_table_info('" + table + "')").Scan(&have); err != nil || have != strings.Count(columns, "|| '|' ||")+1 {
			t.Errorf("%s has %d columns, this test looks at %d (%v)", table, have, strings.Count(columns, "|| '|' ||")+1, err)
		}
		var rows, found int
		if err := db.QueryRow("SELECT count(*), coalesce(sum(instr(lower("+columns+"), 'xylophone') > 0), 0) FROM "+table).Scan(&rows, &found); err != nil || rows == 0 || found != 0 {
			t.Errorf("%s: the page's word is in %d of %d rows (%v)", table, found, rows, err)
		}
	}
	if _, err := s.Redact(page.ID, 1, "Title", strings.ReplaceAll(strings.ToLower(content), "xylophone", "[redacted]"), nil, nil, 601); err != nil {
		t.Fatal(err)
	}
	if st := state(t, s); st.Done != 0 || st.Waiting != 1 {
		t.Errorf("after the redaction: %+v", st)
	}
}

func TestAverage(t *testing.T) {
	one := []float32{0.6, 0.8}
	if got := average([][]float32{one}); !slices.Equal(got, one) {
		t.Errorf("one list: %v", got)
	}
	got := average([][]float32{{1, 0}, {0, 1}, {0, 1}})
	if want, _ := unit([]float64{1, 2}); !slices.Equal(got, want) {
		t.Errorf("three lists: %v, want %v", got, want)
	}
	if got := average([][]float32{{1, 0}, {-1, 0}}); !slices.Equal(got, []float32{1, 0}) {
		t.Errorf("lists that cancel out: %v", got)
	}
}

// More pages than one batch go in several; Run keeps going until none wait.
func TestWorkerBatches(t *testing.T) {
	f := newFake(t)
	s, _ := newStore(t)
	for i := range 130 {
		create(t, s, "p/"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("y", i/26), "Page", "text")
	}
	w, _ := worker(t, f, s)
	w.Every = time.Hour // only the catching up, no waiting
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for state(t, s).Done < 130 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if st := state(t, s); st.Done != 130 || len(f.sent()) != 3 {
		t.Errorf("state %+v after %d requests", st, len(f.sent()))
	}
}

// When the model server fails, pages are still saved and wait; the failure
// is logged once, not at every try, and recovery is logged too.
func TestWorkerFailureLeavesPagesWaiting(t *testing.T) {
	f := newFake(t)
	var mu sync.Mutex
	failing := true
	f.answer = func(w http.ResponseWriter, model string, input []string) {
		mu.Lock()
		defer mu.Unlock()
		if failing {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		writeAnswer(w, model, input, nil)
	}
	s, _ := newStore(t)
	create(t, s, "a", "A", "text")
	w, logs := worker(t, f, s)
	w.Every, w.Retry = 5*time.Millisecond, 5*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	for len(f.sent()) < 5 {
		time.Sleep(5 * time.Millisecond)
	}
	// A page can still be made while the helper fails.
	create(t, s, "b", "B", "more text")
	if st := state(t, s); st.Done != 0 || st.Waiting != 2 {
		t.Errorf("state while failing: %+v", st)
	}
	if st := w.Status(); !strings.Contains(st.LastError, "status 503") || st.ErrorAt.IsZero() {
		t.Errorf("status while failing: %+v", st)
	}
	mu.Lock()
	failing = false
	mu.Unlock()
	// The worker saves the pages first and records the success after, so
	// wait for both before stopping it: a worker stopped in between returns
	// without recording, which is right, but is not what this test is about.
	deadline := time.Now().Add(10 * time.Second)
	for (state(t, s).Done < 2 || w.Status().LastError != "") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if st := state(t, s); st.Done != 2 {
		t.Errorf("state after recovery: %+v", st)
	}
	if st := w.Status(); st.LastError != "" {
		t.Errorf("status after recovery: %+v", st)
	}
	out := logs.String()
	if n := strings.Count(out, "pages not sent"); n != 1 {
		t.Errorf("the failure was logged %d times:\n%s", n, out)
	}
	if !strings.Contains(out, "AI helper: working again") {
		t.Errorf("recovery not logged:\n%s", out)
	}
}

// refuseText answers with an error any request that holds a text with the
// given words, as a model server may for one page it cannot read.
func refuseText(words string) func(http.ResponseWriter, string, []string) {
	return func(w http.ResponseWriter, model string, input []string) {
		for _, text := range input {
			if strings.Contains(text, words) {
				http.Error(w, "cannot read this", http.StatusBadRequest)
				return
			}
		}
		writeAnswer(w, model, input, nil)
	}
}

// One page the model refuses does not hold up the others: after the batch
// fails, the pages go one at a time, the refused one is named in the log and
// waits until its text changes, and the helper counts as working.
func TestWorkerSendsAroundAPageTheModelRefuses(t *testing.T) {
	f := newFake(t)
	f.answer = refuseText("unreadable")
	s, _ := newStore(t)
	create(t, s, "a", "A", "fine text")
	create(t, s, "bad", "Bad", "unreadable text")
	create(t, s, "c", "C", "more fine text")
	w, logs := worker(t, f, s)
	ctx := context.Background()

	if _, err := w.Once(ctx); err != nil {
		t.Fatalf("once: %v", err)
	}
	if n := len(f.sent()); n != 4 {
		t.Errorf("%d requests, want the batch and then each of the 3 pages", n)
	}
	if st := state(t, s); st.Done != 2 || st.Waiting != 1 {
		t.Errorf("state: %+v", st)
	}
	if st := w.Status(); st.Sent != 2 || st.LastError != "" {
		t.Errorf("status: %+v", st)
	}
	if out := logs.String(); strings.Count(out, "page not sent") != 1 || !strings.Contains(out, "path=bad") {
		t.Errorf("log:\n%s", out)
	}

	// The refused page is not sent again, so nothing else is held up by it.
	create(t, s, "d", "D", "a new page")
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if sent := f.sent(); len(sent) != 5 || strings.Join(sent[4].input, "|") != "D\n\na new page" {
		t.Errorf("after a new page: %+v", sent[4:])
	}
	if _, err := w.Once(ctx); err != nil || len(f.sent()) != 5 {
		t.Errorf("the refused page was sent again: %d requests (%v)", len(f.sent()), err)
	}

	// Once its text changes, it is sent again.
	content := "readable now"
	if _, err := s.Update("bad", 1, store.Change{Content: &content}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if st := state(t, s); st.Done != 4 || st.Waiting != 0 {
		t.Errorf("state after the change: %+v", st)
	}
	if len(w.refused) != 0 {
		t.Errorf("still listed as refused after it was sent: %v", w.refused)
	}
}

// Only a model server that turns down a page's text blames the page: a page
// that meets a busy server once (503) while the others go one at a time is not
// left out, and goes with the next try. The failure is still kept for the
// health page, in the person's language too.
func TestWorkerTriesAgainAPageTheServerWasBusyFor(t *testing.T) {
	f := newFake(t)
	var mu sync.Mutex
	busy := true
	refuse := refuseText("unreadable")
	f.answer = func(w http.ResponseWriter, model string, input []string) {
		if len(input) == 1 && strings.Contains(input[0], "flaky") {
			mu.Lock()
			once := busy
			busy = false
			mu.Unlock()
			if once {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
		}
		refuse(w, model, input)
	}
	s, _ := newStore(t)
	create(t, s, "a", "A", "flaky text")
	bad := create(t, s, "bad", "Bad", "unreadable text")
	create(t, s, "c", "C", "more fine text")
	w, logs := worker(t, f, s)
	ctx := context.Background()

	_, err := w.Once(ctx)
	if err == nil || !strings.Contains(err.Error(), "status 503") {
		t.Fatalf("once: %v", err)
	}
	if es := i18n.New(i18n.Spanish).Error(err); !strings.Contains(es, "respondió con el estado 503") {
		t.Errorf("not in Spanish: %s", es)
	}
	if n := len(f.sent()); n != 4 {
		t.Errorf("%d requests, want the batch and then each of the 3 pages", n)
	}
	if st := state(t, s); st.Done != 1 || st.Waiting != 2 {
		t.Errorf("state: %+v", st)
	}
	if len(w.refused) != 1 || w.refused[bad.ID] == "" {
		t.Errorf("left out: %v, want only the refused page", w.refused)
	}
	if out := logs.String(); strings.Count(out, "page not sent") != 1 || !strings.Contains(out, "path=bad") {
		t.Errorf("log:\n%s", out)
	}

	// The next try sends it, without the refused page.
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if sent := f.sent(); len(sent) != 5 || strings.Join(sent[4].input, "|") != "A\n\nflaky text" {
		t.Errorf("the next try: %+v", sent[4:])
	}
	if st := state(t, s); st.Done != 2 || st.Waiting != 1 {
		t.Errorf("state after the next try: %+v", st)
	}
}

// A page long enough to fill a batch by itself, which the model refuses, is
// left out like one refused among others: the older pages behind it are sent,
// and it is not sent again until its text changes.
func TestWorkerSendsAroundALongPageTheModelRefuses(t *testing.T) {
	f := newFake(t)
	f.answer = refuseText("Unreadable")
	s, _ := newStore(t)
	create(t, s, "a", "A", "fine text")
	create(t, s, "b", "B", "more fine text")
	content := strings.Repeat("Words about the nightly backup.\n", 9600)
	if n := len(Chunks("Unreadable", content)); n < MaxBatch {
		t.Fatalf("%d chunks: this test needs a page that fills a batch", n)
	}
	huge := create(t, s, "huge", "Unreadable", content) // the newest: sent first
	w, logs := worker(t, f, s)
	ctx := context.Background()

	if more, err := w.Once(ctx); err != nil || !more {
		t.Fatalf("once: more %v, %v", more, err)
	}
	if len(w.refused) != 1 || w.refused[huge.ID] == "" {
		t.Errorf("left out: %v", w.refused)
	}
	if out := logs.String(); strings.Count(out, "page not sent") != 1 || !strings.Contains(out, "path=huge") {
		t.Errorf("log:\n%s", out)
	}
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if st := state(t, s); st.Done != 2 || st.Waiting != 1 {
		t.Errorf("the pages behind it: %+v", st)
	}
	before := len(f.sent())
	if _, err := w.Once(ctx); err != nil || len(f.sent()) != before {
		t.Errorf("the refused page was sent again: %d requests (%v)", len(f.sent())-before, err)
	}
}

// A page refused alone that does not fill a batch is not left out: nothing
// waits behind it, and the model may be refusing every page.
func TestWorkerBlamesNoLonePage(t *testing.T) {
	f := newFake(t)
	f.answer = refuseText("text")
	s, _ := newStore(t)
	create(t, s, "a", "A", "text")
	w, logs := worker(t, f, s)
	if more, err := w.Once(context.Background()); more || err == nil || !strings.Contains(err.Error(), "status 400") {
		t.Fatalf("once: more %v, %v", more, err)
	}
	if len(w.refused) != 0 || strings.Contains(logs.String(), "page not sent") {
		t.Errorf("the lone page was blamed: %v\n%s", w.refused, logs.String())
	}
}

// failingSave is the store, except that saving one page's numbers fails, as
// on a full disk.
type failingSave struct {
	*store.Store
	fails string // the page's ID
}

func (f failingSave) SaveAIVector(v store.AIVector) error {
	if v.PageID == f.fails {
		return errors.New("disk full")
	}
	return f.Store.SaveAIVector(v)
}

// When saving one page's numbers fails, the pages saved before it count on
// the health page: in a whole batch, and one page at a time.
func TestWorkerCountsThePagesSavedBeforeAFailure(t *testing.T) {
	for _, refused := range []bool{false, true} {
		f := newFake(t)
		f.answer = refuseText("unreadable")
		s, _ := newStore(t)
		fails := create(t, s, "fails", "Fails", "the oldest, saved last")
		if refused {
			create(t, s, "bad", "Bad", "unreadable text") // the batch fails, so pages go one at a time
		}
		create(t, s, "a", "A", "the newest, saved first")
		w, _ := worker(t, f, s)
		w.Pages = failingSave{s, fails.ID}
		if _, err := w.Once(context.Background()); err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Fatalf("one at a time %v: %v", refused, err)
		}
		if n := len(f.sent()); refused && n != 4 || !refused && n != 1 {
			t.Errorf("one at a time %v: %d requests", refused, n)
		}
		if st := state(t, s); st.Done != 1 {
			t.Errorf("one at a time %v: state %+v", refused, st)
		}
		if st := w.Status(); st.Sent != 1 {
			t.Errorf("one at a time %v: the page saved first is not counted: %+v", refused, st)
		}
	}
}

// Which answers blame the page that was sent.
func TestRefusal(t *testing.T) {
	for code, want := range map[int]bool{
		400: true, 413: true, 422: true,
		401: false, 403: false, 404: false, 408: false, 429: false,
		500: false, 502: false, 503: false, 504: false,
	} {
		if got := refusal(&StatusError{Code: code, err: errors.New("x")}); got != want {
			t.Errorf("status %d: %v, want %v", code, got, want)
		}
	}
	if refusal(errors.New("no answer")) || refusal(nil) {
		t.Error("an error without a status blames the page")
	}
}

// When every page of a failed batch fails alone too, the model is not
// working: no page is to blame or left out, and the failure is kept for the
// health page, to be tried again later.
func TestWorkerBlamesNoPageWhenEveryPageFails(t *testing.T) {
	f := newFake(t)
	f.answer = refuseText("text")
	s, _ := newStore(t)
	create(t, s, "a", "A", "text")
	create(t, s, "b", "B", "more text")
	w, logs := worker(t, f, s)
	ctx := context.Background()
	if _, err := w.Once(ctx); err == nil || !strings.Contains(err.Error(), "status 400") {
		t.Fatalf("once: %v", err)
	}
	if n := len(f.sent()); n != 3 {
		t.Errorf("%d requests, want the batch and each of the 2 pages", n)
	}
	if _, err := w.Once(ctx); err == nil {
		t.Fatal("the second try worked")
	}
	if sent := f.sent(); len(sent) != 6 || len(sent[3].input) != 2 {
		t.Errorf("not both pages tried again: %+v", sent[3:])
	}
	if st := state(t, s); st.Done != 0 || st.Waiting != 2 {
		t.Errorf("state: %+v", st)
	}
	if out := logs.String(); strings.Contains(out, "page not sent") {
		t.Errorf("a page was blamed:\n%s", out)
	}
}

// A model server that does not answer at all is no page's fault: the pages
// are not sent again one at a time, which would only wait longer.
func TestWorkerDoesNotSplitWhenTheServerDoesNotAnswer(t *testing.T) {
	f := newFake(t)
	f.answer = func(w http.ResponseWriter, model string, input []string) {
		time.Sleep(300 * time.Millisecond)
		writeAnswer(w, model, input, nil)
	}
	s, _ := newStore(t)
	create(t, s, "a", "A", "text")
	create(t, s, "b", "B", "more text")
	w, _ := worker(t, f, s)
	w.Client.http.Timeout = 50 * time.Millisecond
	if _, err := w.Once(context.Background()); err == nil || !unreached(err) {
		t.Fatalf("once: %v", err)
	}
	if n := len(f.sent()); n != 1 {
		t.Errorf("%d requests to a server that does not answer", n)
	}
}

// If the server stops answering while the pages go one at a time, the page
// it was given is not blamed for it: the rest wait for the next try.
func TestWorkerBlamesNoPageWhenTheServerGoesAway(t *testing.T) {
	f := newFake(t)
	var mu sync.Mutex
	away := true
	f.answer = func(w http.ResponseWriter, model string, input []string) {
		mu.Lock()
		gone := away
		mu.Unlock()
		switch {
		case len(input) > 1:
			http.Error(w, "cannot read these", http.StatusBadRequest)
		case gone && strings.Contains(input[0], "second"):
			time.Sleep(300 * time.Millisecond)
		default:
			writeAnswer(w, model, input, nil)
		}
	}
	s, _ := newStore(t)
	create(t, s, "a", "A", "first")
	create(t, s, "b", "B", "second")
	create(t, s, "c", "C", "third")
	w, logs := worker(t, f, s)
	w.Client.http.Timeout = 50 * time.Millisecond
	ctx := context.Background()
	if _, err := w.Once(ctx); !unreached(err) {
		t.Fatalf("once: %v", err)
	}
	if out := logs.String(); strings.Contains(out, "page not sent") {
		t.Errorf("a page was blamed:\n%s", out)
	}
	if st := w.Status(); st.Sent != 1 {
		t.Errorf("the page done before is not counted: %+v", st)
	}
	mu.Lock()
	away = false
	mu.Unlock()
	for range 3 {
		if _, err := w.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if st := state(t, s); st.Done != 3 || st.Waiting != 0 {
		t.Errorf("state after the server came back: %+v", st)
	}
}

// A page whose file was changed outside Fipni is not sent (Fipni has not
// accepted that text); the other pages are. A trashed page's numbers are
// forgotten.
func TestWorkerSkipsOutsideChangesAndForgetsTrash(t *testing.T) {
	f := newFake(t)
	s, dir := newStore(t)
	create(t, s, "edited", "Edited", "as Fipni saved it")
	create(t, s, "fine", "Fine", "text")
	trashed := create(t, s, "trashed", "Trashed", "text")
	w, _ := worker(t, f, s)
	if _, err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("trashed", trashed.Revision, store.Author{}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "pages", "edited.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(data, []byte("a secret typed by hand")...), 0o600); err != nil {
		t.Fatal(err)
	}
	content := "changed by an agent"
	if _, err := s.Update("fine", 1, store.Change{Content: &content}); err != nil {
		t.Fatal(err)
	}
	// "edited" still has its old numbers, made from the text Fipni saved; to
	// make it wait, give it a new model.
	w.Client = client(t, f.server.URL, "m2")
	if _, err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	last := f.sent()[len(f.sent())-1]
	if strings.Contains(strings.Join(last.input, "|"), "by hand") || !strings.Contains(strings.Join(last.input, "|"), "changed by an agent") {
		t.Errorf("sent: %q", last.input)
	}
	if n, err := s.AIForget(); err != nil || n != 0 {
		t.Errorf("trashed numbers were not forgotten by the worker: %d %v", n, err)
	}
	if st, _ := s.AIState("m2"); st.Done != 1 || st.Waiting != 1 {
		t.Errorf("state: %+v", st)
	}
}

// After a failure the worker waits Retry, not Every, so a model server that
// is off is not asked again every few seconds.
func TestWorkerWaitsLongerAfterAFailure(t *testing.T) {
	f := newFake(t)
	f.answer = func(w http.ResponseWriter, _ string, _ []string) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}
	s, _ := newStore(t)
	create(t, s, "a", "A", "text")
	w, _ := worker(t, f, s)
	w.Every, w.Retry = time.Millisecond, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	time.Sleep(200 * time.Millisecond)
	cancel()
	<-done
	if n := len(f.sent()); n != 1 {
		t.Errorf("%d requests in 200 ms with a failing server", n)
	}
}

// The worker asks how much the model reads at once when it starts, again only
// while nothing answers, and keeps it for the health page. Pages are sent
// meanwhile, and a failure of this question is no failure of the helper.
func TestWorkerAsksHowMuchTheModelReads(t *testing.T) {
	f := newFake(t)
	var mu sync.Mutex
	tries, up := 0, false
	f.show = func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if tries++; !up {
			panic(http.ErrAbortHandler) // the connection closes with no answer
		}
		ollamaAnswer("num_ctx 1024", nil)(w, r)
	}
	s, _ := newStore(t)
	create(t, s, "a", "A", "text")
	w, logs := worker(t, f, s)
	w.Every, w.Retry = 5*time.Millisecond, 5*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not in time: %s", what)
			}
		}
	}
	until("a page sent while the question fails", func() bool { return state(t, s).Done == 1 && len(f.questions()) >= 3 })
	if st := w.Status(); st.ModelReads != 0 || st.LastError != "" {
		t.Errorf("while nothing answers: %+v", st)
	}
	mu.Lock()
	up = true
	mu.Unlock()
	until("the answer kept", func() bool { return w.Status().ModelReads == 1024 })
	asked := len(f.questions())
	time.Sleep(50 * time.Millisecond)
	if n := len(f.questions()); n != asked {
		t.Errorf("asked %d more times after the answer", n-asked)
	}
	cancel()
	<-done
	if out := logs.String(); strings.Contains(out, "WARN") {
		t.Errorf("logged:\n%s", out)
	}
}

// A server that never answers the question holds up neither the pages nor the
// end of the worker.
func TestWorkerDoesNotWaitForTheQuestion(t *testing.T) {
	f := newFake(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.show = func(w http.ResponseWriter, r *http.Request) { <-release }
	s, _ := newStore(t)
	create(t, s, "a", "A", "text")
	w, _ := worker(t, f, s)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	begin := time.Now()
	go func() { defer close(done); w.Run(ctx) }()
	for state(t, s).Done != 1 && time.Since(begin) < 10*time.Second {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if took := time.Since(begin); state(t, s).Done != 1 || took > 4*time.Second {
		t.Errorf("after %v: %+v", took, state(t, s))
	}
}
