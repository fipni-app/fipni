package server

import (
	"net/http/httptest"
	"testing"
)

// The meter counts characters, not bytes, even when one is split across two
// writes.
func TestCounterCountsCharacters(t *testing.T) {
	c := &counter{ResponseWriter: httptest.NewRecorder()}
	for _, part := range []string{"a", "\xc3", "\xa9", "€", "𝄞z"} { // "é" comes in two writes
		c.Write([]byte(part))
	}
	if c.chars != 5 {
		t.Errorf("counted %d characters in a, é, €, 𝄞, z", c.chars)
	}
}
