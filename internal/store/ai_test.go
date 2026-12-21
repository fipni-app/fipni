package store

import (
	"database/sql"
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

func waitingPaths(t *testing.T, s *Store, model string) []string {
	t.Helper()
	var paths []string
	for _, w := range must[[]AIWaiting](t)(s.AIWaiting(model, 100)) {
		paths = append(paths, w.Path)
	}
	slices.Sort(paths)
	return paths
}

// A page waits until its numbers are saved, and again after any change to
// it; trashed pages neither wait nor count, and a new model makes every
// page wait.
func TestAIWaitingAndDone(t *testing.T) {
	s := open(t, t.TempDir())
	a := must[Page](t)(s.Create("a", "A", "first", nil, Author{}))
	b := must[Page](t)(s.Create("b", "B", "second", nil, Author{}))
	if got := waitingPaths(t, s, "m"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("waiting: %v", got)
	}
	save := func(p Page, model string, numbers []float32, characters, chunks int) {
		t.Helper()
		if err := s.SaveAIVector(AIVector{PageID: p.ID, Hash: p.Hash, Model: model, Numbers: numbers, Characters: characters, Chunks: testChunks(chunks)}); err != nil {
			t.Fatal(err)
		}
	}
	save(a, "m", []float32{0.6, 0.8}, 8, 1)
	save(b, "m", []float32{1, 0}, 20000, 6)
	if got := waitingPaths(t, s, "m"); len(got) != 0 {
		t.Errorf("waiting after saving: %v", got)
	}
	vectors := must[[]AIVector](t)(s.AIVectors("m"))
	if len(vectors) != 2 || vectors[0].Path != "a" || !slices.Equal(vectors[0].Numbers, []float32{0.6, 0.8}) ||
		vectors[1].Characters != 20000 {
		t.Errorf("vectors: %+v", vectors)
	}
	state := must[AIState](t)(s.AIState("m"))
	if state.Pages != 2 || state.Done != 2 || state.Waiting != 0 || state.Chunks != 7 || state.Characters != 20008 {
		t.Errorf("state: %+v", state)
	}

	// A new model: everything waits, and the old numbers do not count.
	if got := waitingPaths(t, s, "other"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("waiting for another model: %v", got)
	}
	if got := must[[]AIVector](t)(s.AIVectors("other")); len(got) != 0 {
		t.Errorf("another model's numbers counted: %v", got)
	}

	// Any change to the page (here only its tags) changes its fingerprint.
	tags := []string{"x"}
	must[Page](t)(s.Update("a", 1, Change{Tags: &tags}))
	if got := waitingPaths(t, s, "m"); !slices.Equal(got, []string{"a"}) {
		t.Errorf("waiting after a change: %v", got)
	}
	if got := must[[]AIVector](t)(s.AIVectors("m")); len(got) != 1 || got[0].Path != "b" {
		t.Errorf("out-of-date numbers counted: %v", got)
	}

	// Trashed: not waiting, not counted, and forgotten.
	must[Record](t)(s.Delete("b", 1, Author{}))
	state = must[AIState](t)(s.AIState("m"))
	if state.Pages != 1 || state.Done != 0 || state.Waiting != 1 || state.Chunks != 0 || state.Characters != 0 {
		t.Errorf("state after the trash: %+v", state)
	}
	if n := must[int64](t)(s.AIForget()); n != 1 {
		t.Errorf("forgot %d", n)
	}
	if n := len(chunkRows(t, s, b.ID)); n != 0 {
		t.Errorf("%d chunks of a trashed page left", n)
	}
	if n := len(chunkRows(t, s, a.ID)); n != 1 {
		t.Errorf("%d chunks left of a page in use", n)
	}
	if n := must[int64](t)(s.AIForget()); n != 0 {
		t.Errorf("forgot %d again", n)
	}

	// Moved: the numbers still count, at the new path.
	a = must[Page](t)(s.Get("a"))
	save(a, "m", []float32{1}, 1, 1)
	must[Record](t)(s.Move("a", a.Revision, "moved/a", Author{}))
	// The file keeps its fingerprint (the path is not in it), so nothing is
	// sent again.
	if got := must[[]AIVector](t)(s.AIVectors("m")); len(got) != 1 || got[0].Path != "moved/a" {
		t.Errorf("after a move: %v", got)
	}
	if w := waitingPaths(t, s, "m"); len(w) != 0 {
		t.Errorf("waiting after a move: %v", w)
	}
}

// testChunks makes n made-up chunks, each with numbers of its own.
func testChunks(n int) []AIChunk {
	var chunks []AIChunk
	for i := range n {
		chunks = append(chunks, AIChunk{Start: 10 * i, End: 10*i + 10, HeadingAt: i - 1, Numbers: []float32{float32(i), 0.5}})
	}
	return chunks
}

// chunkRows reads a page's chunks, in order.
func chunkRows(t *testing.T, s *Store, id string) []AIChunk {
	t.Helper()
	rows := must[*sql.Rows](t)(s.db.Query(`SELECT chunk_index, start_at, end_at, heading_at, numbers FROM ai_chunks
		WHERE page_id = ? ORDER BY chunk_index`, id))
	defer rows.Close()
	var out []AIChunk
	for rows.Next() {
		var c AIChunk
		var index int
		var blob []byte
		if err := rows.Scan(&index, &c.Start, &c.End, &c.HeadingAt, &blob); err != nil {
			t.Fatal(err)
		}
		if index != len(out) {
			t.Errorf("chunk %d has the number %d", len(out), index)
		}
		c.Numbers = blobToNumbers(blob)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Saving a page replaces all its chunks, also when it has fewer now, and no
// other page's. A save that fails half way changes nothing.
func TestSaveAIVectorReplacesChunks(t *testing.T) {
	s := open(t, t.TempDir())
	page := must[Page](t)(s.Create("a", "A", "text", nil, Author{}))
	other := must[Page](t)(s.Create("b", "B", "text", nil, Author{}))
	same := func(a, b AIChunk) bool {
		return a.Start == b.Start && a.End == b.End && a.HeadingAt == b.HeadingAt && slices.Equal(a.Numbers, b.Numbers)
	}
	vector := func(p Page, chunks []AIChunk) AIVector {
		return AIVector{PageID: p.ID, Hash: p.Hash, Model: "m", Numbers: []float32{1}, Characters: 100 * len(chunks), Chunks: chunks}
	}
	five, three := testChunks(5), testChunks(3)
	for _, v := range []AIVector{vector(page, five), vector(other, three)} {
		if err := s.SaveAIVector(v); err != nil {
			t.Fatal(err)
		}
	}
	if got := chunkRows(t, s, page.ID); !slices.EqualFunc(got, five, same) {
		t.Fatalf("saved %+v", got)
	}

	// The page's own row cannot be written: its five chunks must still stand.
	if _, err := s.db.Exec("ALTER TABLE ai_vectors RENAME TO away"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAIVector(vector(page, testChunks(2))); err == nil {
		t.Fatal("saved without the table")
	}
	if _, err := s.db.Exec("ALTER TABLE away RENAME TO ai_vectors"); err != nil {
		t.Fatal(err)
	}
	if got := chunkRows(t, s, page.ID); !slices.EqualFunc(got, five, same) {
		t.Errorf("after a save that failed: %+v", got)
	}

	two := testChunks(2)
	two[0].Start = 3
	if err := s.SaveAIVector(vector(page, two)); err != nil {
		t.Fatal(err)
	}
	if got := chunkRows(t, s, page.ID); !slices.EqualFunc(got, two, same) {
		t.Errorf("5 chunks replaced by 2: %+v", got)
	}
	if got := chunkRows(t, s, other.ID); !slices.EqualFunc(got, three, same) {
		t.Errorf("another page's chunks: %+v", got)
	}
	if st := must[AIState](t)(s.AIState("m")); st.Done != 2 || st.Chunks != 5 || st.Characters != 500 {
		t.Errorf("state: %+v", st)
	}
}

// AIChunks gives the chunks that still count, each page's one after another and
// in order: none of a page changed since or in the trash, nor another model's.
func TestAIChunks(t *testing.T) {
	s := open(t, t.TempDir())
	want := map[string]int{} // how many chunks, by page ID
	for _, p := range []struct {
		path, model string
		chunks      int
	}{{"a", "m", 12}, {"b", "m", 3}, {"changed", "m", 2}, {"trashed", "m", 2}, {"other-model", "m2", 2}} {
		page := must[Page](t)(s.Create(p.path, "T", "text", nil, Author{}))
		if err := s.SaveAIVector(AIVector{PageID: page.ID, Hash: page.Hash, Model: p.model, Numbers: []float32{1}, Chunks: testChunks(p.chunks)}); err != nil {
			t.Fatal(err)
		}
		if p.path == "a" || p.path == "b" {
			want[page.ID] = p.chunks
		}
	}
	content := "new text"
	must[Page](t)(s.Update("changed", 1, Change{Content: &content}))
	must[Record](t)(s.Delete("trashed", 1, Author{}))

	got := map[string]int{}
	last := ""
	if err := s.AIChunks("m", func(id string, c AIChunk) {
		if id != last && got[id] > 0 {
			t.Errorf("the chunks of %s are not together", id)
		}
		last = id
		n := testChunks(12)[got[id]]
		if c.Start != n.Start || c.End != n.End || c.HeadingAt != n.HeadingAt || !slices.Equal(c.Numbers, n.Numbers) {
			t.Errorf("chunk %d of %s: %+v, want %+v", got[id], id, c, n)
		}
		got[id]++
	}); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("chunks by page: %v, want %v", got, want)
	}
}

// A data folder from before migration 18, with numbers made from the first
// 16,000 characters of a page: those go and the page waits to be done whole.
// The copy from before the upgrade still has them.
func TestUpgradeToChunks(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	page := must[Page](t)(s.Create("kept", "Kept", "text", nil, Author{}))
	s.Close()
	old := must[[]byte](t)(migrationFiles.ReadFile("migrations/0015_ai.sql"))
	db := must[*sql.DB](t)(sql.Open("sqlite", filepath.Join(dir, "fipni.db")))
	_, err := db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; DROP TABLE ai_vectors; " + string(old) + "; PRAGMA user_version = 17")
	if err == nil {
		_, err = db.Exec(`INSERT INTO ai_vectors VALUES (?, ?, 'm', x'0000803f', 16000, 20000, 1)`, page.ID, page.Hash)
	}
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}

	s = open(t, dir)
	if got := must[[]AIVector](t)(s.AIVectors("m")); len(got) != 0 {
		t.Errorf("old numbers still count: %+v", got)
	}
	if got := waitingPaths(t, s, "m"); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("waiting after the upgrade: %v", got)
	}
	if got := must[Page](t)(s.Get("kept")); got.Hash != page.Hash || got.Content != "text" {
		t.Errorf("the page changed: %+v", got)
	}
	if err := s.SaveAIVector(AIVector{PageID: page.ID, Hash: page.Hash, Model: "m", Numbers: []float32{1}, Chunks: testChunks(2)}); err != nil {
		t.Fatal(err)
	}
	if len(waitingPaths(t, s, "m")) != 0 || len(chunkRows(t, s, page.ID)) != 2 {
		t.Error("the page cannot be done again")
	}

	before := must[*sql.DB](t)(sql.Open("sqlite", filepath.Join(dir, "fipni.db.before-upgrade-from-17")))
	defer before.Close()
	var sent int
	if err := before.QueryRow("SELECT sent FROM ai_vectors").Scan(&sent); err != nil || sent != 16000 {
		t.Errorf("the copy from before: %d, %v", sent, err)
	}
	if SchemaVersion() != 21 {
		t.Errorf("schema version %d", SchemaVersion())
	}
}

// AIPage reads a page in use by its ID, and refuses one in the trash.
func TestAIPage(t *testing.T) {
	s := open(t, t.TempDir())
	p := must[Page](t)(s.Create("notes/p", "P", "text", nil, Author{}))
	got := must[Page](t)(s.AIPage(p.ID))
	if got.Content != "text" || got.Path != "notes/p" || got.Hash != p.Hash {
		t.Errorf("read: %+v", got)
	}
	must[Record](t)(s.Delete("notes/p", 1, Author{}))
	_, err := s.AIPage(p.ID)
	wantErr(t, err, ErrNotFound)
	_, err = s.AIPage("no-such-id")
	wantErr(t, err, ErrNotFound)
}

// A data folder from before M11 gets the table, empty, and its pages wait.
func TestUpgradeAddsAIVectors(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("kept", "Kept", "text", nil, Author{}))
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; PRAGMA user_version = 14")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	if got := waitingPaths(t, s, "m"); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("waiting after the upgrade: %v", got)
	}
}
