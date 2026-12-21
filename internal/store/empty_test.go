package store

import "testing"

// Empty means nothing has ever happened: no page, not even in the trash, and
// no line in the activity log (decision 12). Either one is enough to count.
func TestEmptyMeansNothingEverHappened(t *testing.T) {
	s := open(t, t.TempDir())
	empty := func(why string, want bool) {
		t.Helper()
		got, err := s.Empty()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: Empty() = %v, want %v", why, got, want)
		}
	}
	empty("a new install", true)

	if err := s.Log(Entry{Agent: "person", Action: "secrets_init"}); err != nil {
		t.Fatal(err)
	}
	empty("one line in the log, no page", false)

	if _, err := s.Create("notes/one", "One", "made-up text", nil, Author{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM activity"); err != nil {
		t.Fatal(err)
	}
	empty("a page, with the log emptied", false)
}
