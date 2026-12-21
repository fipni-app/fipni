package core

import (
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// Naming the first line of a private key block takes the whole block, as a
// redaction without --line does: the lines under that line are the key.
// A made-up block, not a key.
func TestRedactANamedLineThatStartsAKeyBlock(t *testing.T) {
	block := []string{"-----BEGIN OPENSSH " + "PRIVATE KEY-----", "madeupkeylineone", "madeupkeylinetwo", "-----END OPENSSH PRIVATE KEY-----"}
	text := "my server key\n" + strings.Join(block, "\n") + "\nend"
	if got, n := Scrub(text, []int{2}); got != "my server key\n"+Redacted+" private key\nend" || n != 1 {
		t.Errorf("Scrub with line 2 named = %q, %d pieces", got, n)
	}
	// A named line inside a block also goes with the whole block.
	if got, _ := Scrub(text, []int{3}); strings.Contains(got, "madeupkeyline") || strings.Contains(got, "END OPENSSH") {
		t.Errorf("Scrub with line 3 named = %q", got)
	}

	st, s, _ := redactFixture(t)
	page, err := st.Create("ops/server", "Server", text, nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "ops/server", 1, store.Change{Content: str("my server key is in Fipni's secrets\nend")}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Redact(st, "ops/server", 1, []int{2}, nil); err != nil {
		t.Fatal(err)
	}
	old, err := st.Revision(page.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range block {
		if strings.Contains(old.Content, line) {
			t.Errorf("the old version still holds a line of the key block:\n%s", old.Content)
			break
		}
	}
	// Nothing is left that a second redaction could not see.
	if _, steps, err := PlanRedact(st, "ops/server", 0, nil, nil); err != nil || len(steps) != 0 {
		t.Errorf("a second look: %+v %v", steps, err)
	}
}
