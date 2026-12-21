package api

import (
	"testing"

	"github.com/fipni-app/fipni/internal/core"
)

// Every refusal core can give reaches REST agents with its own status, never
// as 500. The two left out never come through REST this way: a waiting change
// is answered by fail itself, and the recovery key is only typed by a person.
func TestEveryErrorCodeHasAStatus(t *testing.T) {
	for _, code := range core.ErrorCodes() {
		if code == "approval_needed" || code == "not_the_recovery_key" {
			continue
		}
		if _, ok := statuses[code]; !ok {
			t.Errorf("%s has no HTTP status", code)
		}
	}
}
