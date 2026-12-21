package test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// No file in the project may hold an invisible formatting character, such as
// one that reverses the order text is shown in (U+202E) or a zero-width space.
// In code such a character can make what a reviewer reads differ from what the
// compiler sees; in the docs the reader sees nothing where an example should
// be. Three had slipped in, each meant as the written code `\u202e` (open
// question 19). Tests that need one write it as an escape, as the code does.
func TestNoHiddenCharacters(t *testing.T) {
	skip := map[string]bool{"data": true, "data-backups": true, "dist": true}
	checked := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != ".." && (strings.HasPrefix(name, ".") || skip[name] || strings.HasPrefix(name, "data.restoring-")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) {
			return nil // a built program or other binary file, not text
		}
		checked++
		for i, line := range strings.Split(string(data), "\n") {
			for _, r := range line {
				// Cf: formatting characters; Co: private use, which show as nothing
				// or a box (two slipped into the snippet code, open question 22).
				if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r) {
					// Name the character by its code, never print it.
					t.Errorf("%s:%d holds the hidden character U+%04X: write it as \\u%04x", path, i+1, r, r)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 100 {
		t.Fatalf("checked only %d files: the walk no longer finds the project", checked)
	}
}
