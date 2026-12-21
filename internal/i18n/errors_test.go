package i18n

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

// An Error reads as before in English, in Spanish where it reaches a person,
// and still says what it is to errors.Is, however deep it is held.
func TestErrors(t *testing.T) {
	catalogs[English]["test_bad"] = "not a usable backup"
	catalogs[Spanish]["test_bad"] = "no es una copia utilizable"
	catalogs[English]["test_why"] = "%v: it holds %d files (%q)"
	catalogs[Spanish]["test_why"] = "%v: tiene %d archivos (%q)"
	t.Cleanup(func() {
		for _, lang := range []string{English, Spanish} {
			delete(catalogs[lang], "test_bad")
			delete(catalogs[lang], "test_why")
		}
	})
	bad := Err("test_bad")
	why := Err("test_why", bad, 3, "x")
	english, spanish := New(English), New(Spanish)

	if got := why.Error(); got != `not a usable backup: it holds 3 files ("x")` {
		t.Errorf("Error() = %q", got)
	}
	if got := spanish.Error(why); got != `no es una copia utilizable: tiene 3 archivos ("x")` {
		t.Errorf("in Spanish: %q", got)
	}
	if !errors.Is(why, bad) || !errors.Is(fmt.Errorf("outer: %w", why), bad) {
		t.Error("errors.Is no longer finds the error held inside")
	}
	if errors.Is(why, Err("test_bad")) {
		t.Error("two errors made apart count as the same one")
	}

	// An error from elsewhere, alone or held inside, is shown as it is.
	held := Err("test_why", fs.ErrPermission, 1, "y")
	if got := spanish.Error(held); got != `permission denied: tiene 1 archivos ("y")` || !errors.Is(held, fs.ErrPermission) {
		t.Errorf("an error from elsewhere: %q", got)
	}
	if got := spanish.Error(fs.ErrNotExist); got != "file does not exist" {
		t.Errorf("an error from elsewhere alone: %q", got)
	}

	// errors.Join: each part in the person's language, on its own line.
	joined := errors.Join(bad, fs.ErrExist)
	if got := spanish.Error(joined); got != "no es una copia utilizable\nfile already exists" {
		t.Errorf("joined: %q", got)
	}
	// fmt.Errorf with two %w has text of its own, which is kept.
	two := fmt.Errorf("first %w then %w", bad, fs.ErrExist)
	if got := spanish.Error(two); got != two.Error() {
		t.Errorf("two %%w: %q", got)
	}
	if english.Error(nil) != "" {
		t.Error("no error should show nothing")
	}
}
