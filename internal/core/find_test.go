package core

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

func TestHugeIndexIsCutShortAndSaysSo(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	settings := config.Default()
	settings.BrakeWindow = "off" // this test makes hundreds of pages at once, on purpose
	service := New(s, settings)
	service.mustJoin(t, "tester")
	if got, err := service.Index("tester", ""); err != nil || got != "# Index (pages: 0)\n" {
		t.Errorf("empty index: %q, %v", got, err)
	}
	for i := range maxIndexPages + 3 {
		if _, err := service.Create("tester", NewPage{Path: fmt.Sprintf("many/p%04d", i), Title: "T"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := service.Index("tester", "")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "\n- many/"); n != maxIndexPages {
		t.Errorf("%d pages listed", n)
	}
	if !strings.Contains(got, "(pages: 503)") || !strings.Contains(got, "Not shown: 3 more pages") {
		t.Errorf("the cut is not announced:\n%s", got[len(got)-200:])
	}
}
