package core

import "testing"

// Tokens are estimated at four characters each, rounded up: a little text
// is never shown as no tokens at all.
func TestEstimateTokens(t *testing.T) {
	for chars, want := range map[int64]int64{0: 0, 1: 1, 4: 1, 5: 2, 8: 2, 4001: 1001} {
		if got := EstimateTokens(chars); got != want {
			t.Errorf("EstimateTokens(%d) = %d, want %d", chars, got, want)
		}
	}
}
