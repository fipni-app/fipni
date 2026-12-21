package core

import (
	"strings"
	"testing"
)

// What a refused request was aimed at goes into the log, which every agent
// that may read pages can read. When it looks like a secret, or is a secret's
// name that is no name at all (a value sent in the wrong field), the log keeps
// a fixed note in its place. Made-up values only.
func TestARefusalLogsNoSecretLikeTarget(t *testing.T) {
	v := newVault(t)
	v.mustJoin(t, "alice")
	token := "sk-test-FAKEFAKEFAKEFAKEFAKE0001" // the scanner's sk- shape
	plain := "made-up-pass-4417"                // not a name, and not a shape the scanner knows

	if _, err := v.CreateSecret("alice", token, "STRIPE_KEY"); err == nil {
		t.Fatal("a secret with a token for a name was made")
	}
	if _, err := v.CreateSecret("alice", plain, "DB_PASSWORD"); err == nil {
		t.Fatal("a secret with a value for a name was made")
	}
	if _, err := v.ReadSecret("alice", plain); err == nil {
		t.Fatal("a secret was read by a value")
	}
	if _, err := v.Create("alice", NewPage{Path: "keys/" + token, Title: "x", Content: "y"}); err == nil {
		t.Fatal("a page was made at a path holding a token")
	}
	if _, err := v.ReadSecret("alice", "NO_SUCH_SECRET"); err == nil {
		t.Fatal("a secret that does not exist was read")
	}

	entries, err := v.store.Activity("alice", 100)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	paths := map[string]int{}
	for _, e := range entries {
		all.WriteString(e.Action + " " + e.Path + " " + e.Detail + "\n")
		paths[e.Path]++
	}
	for what, value := range map[string]string{"the token": token, "the value": plain} {
		if strings.Contains(all.String(), value) {
			t.Errorf("the log holds %s:\n%s", what, all.String())
		}
	}
	if paths[targetNotAName] != 3 || paths[targetLikeSecret] != 1 {
		t.Errorf("the notes in place of the targets: %d %q and %d %q; want 3 and 1:\n%s",
			paths[targetNotAName], targetNotAName, paths[targetLikeSecret], targetLikeSecret, all.String())
	}
	// A real name is still logged: it says what was asked for.
	if paths["NO_SUCH_SECRET"] != 1 {
		t.Errorf("a valid secret name was not logged:\n%s", all.String())
	}
}
