package test

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The whole-program tests run three ways (M11, "done when": turn the helper
// on and off, with everything else unchanged), chosen by FIPNI_TEST_AI:
//
//	off (or unset)  the AI helper is off, as by default
//	fake            on, with a fake model server in this test process
//	unreachable     on, at an address on this computer where nothing listens,
//	                as when LM Studio is closed
//
// Every test that does not test the helper itself writes its config.json with
// writeConfig, which adds the helper's settings in the last two modes. The
// tests in ai_test.go set the helper themselves and are the same in all
// three.
var aiMode = os.Getenv("FIPNI_TEST_AI")

var (
	aiOnce      sync.Once
	aiAddress   string
	aiRequests  *atomic.Int64 // requests to the fake model, in the fake mode
	aiModelName = "fake-embed"
)

// aiSettingsAddress is ai_url for the mode, starting what it needs once.
func aiSettingsAddress(t *testing.T) string {
	t.Helper()
	aiOnce.Do(func() {
		switch aiMode {
		case "fake":
			// Lives as long as the test process: the servers of many tests use it.
			server, requests, _ := newFakeModel()
			aiAddress, aiRequests = server.URL, requests
		case "unreachable":
			// A port that was free a moment ago and is closed again: a
			// connection there is refused, as when the model server is not
			// running.
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				panic(err)
			}
			aiAddress = "http://" + listener.Addr().String()
			listener.Close()
		}
	})
	return aiAddress
}

// writeConfig writes config.json into dir with the settings in text, plus
// the AI helper's for the mode the tests run in.
func writeConfig(t *testing.T, dir, text string) {
	t.Helper()
	settings := map[string]any{}
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		t.Fatalf("a test's settings are not JSON: %v", err)
	}
	switch aiMode {
	case "", "off":
	case "fake", "unreachable":
		settings["ai_url"] = aiSettingsAddress(t)
		settings["ai_model"] = aiModelName
	default:
		t.Fatalf("FIPNI_TEST_AI must be off, fake or unreachable, not %q", aiMode)
	}
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The mode really reaches the program: a test that passes in all three ways
// proves nothing if the helper was off in all three. A search with words on
// a server started like every other test's shows which way it ran.
func TestTheAIModeIsUsed(t *testing.T) {
	fipni := build(t)
	server := start(t, fipni, dataDir(t))
	if status, _, err := server.request("POST", "/api/v1/pages",
		map[string]any{"path": "test/mode", "title": "Mode", "content": "a page about the nightly backup"}); err != nil || status != 201 {
		t.Fatalf("write: %d %v", status, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		status, body, err := server.request("GET", "/api/v1/search?q=backup", nil)
		if err != nil || status != 200 {
			t.Fatalf("search: %d %v", status, err)
		}
		meaning, hasMeaning := body["by_meaning"].([]any)
		note, _ := body["meaning_note"].(string)
		switch aiMode {
		case "", "off":
			if _, found := body["by_meaning"]; found || len(body) != 2 {
				t.Fatalf("off: the answer has the helper's fields: %v", body)
			}
			t.Logf("off: %v", body)
			return
		case "fake":
			if hasMeaning && len(meaning) == 1 && note == "" {
				if aiRequests.Load() == 0 {
					t.Fatal("fake: by_meaning answered, but the fake model counted no request")
				}
				t.Logf("fake: by_meaning %v; the fake model has had %d requests", meaning, aiRequests.Load())
				return
			}
		case "unreachable":
			if strings.Contains(note, "did not run") {
				t.Logf("unreachable: meaning_note %q", note)
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: no sign of the helper after 10 s: %v", aiMode, body)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// waitUntilCounted waits, in the fake mode only, until the AI helper has
// counted every page a search finds, so an answer no longer depends on how
// far its background work has got. It fails after 15 seconds rather than
// waiting for ever. With the helper off there is nothing to wait for, and
// with the model unreachable it never counts, and every answer says so alike.
func waitUntilCounted(t *testing.T, server *running, search string) {
	t.Helper()
	if aiMode != "fake" {
		return
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		status, body, err := server.request("GET", search, nil)
		if err != nil || status != 200 {
			t.Fatalf("%s: %d %v", search, status, err)
		}
		if _, waiting := body["meaning_note"]; !waiting {
			if _, on := body["by_meaning"]; !on {
				t.Fatalf("%s: the helper should be on, but the answer has no by_meaning: %v", search, body)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the AI helper had not counted every page after 15 s; the last answer to %s was %v", search, body)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
