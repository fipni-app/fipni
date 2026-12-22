package store

import (
	"errors"
	"strings"
	"testing"
)

// When the current version is redacted, the old copy is scrubbed before the
// redaction's own log line is written: a stop between the two leaves no line
// saying that version was done while its copy still holds the text. The new
// version's own line still records that a redaction happened.
func TestRedactOfTheCurrentVersionLogsAfterScrubbing(t *testing.T) {
	s := open(t, t.TempDir())
	clock(s)
	r, err := s.Create("notes/a", "A", "line one\nmadeupsecretline\nline three", nil, Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stopped here")
	s.crash = func(step string) error {
		if step == stepScrubCopy {
			return stop
		}
		return nil
	}
	if _, err := s.Redact(r.ID, 1, "A", "line one\n[redacted]\nline three", nil, nil, 1); !errors.Is(err, stop) {
		t.Fatalf("the stop: %v", err)
	}
	old, _, _ := readFile(s.root, revisionFile(r.ID, 1))
	if !strings.Contains(string(old), "madeupsecretline") {
		t.Fatal("the test stopped too late: the old copy is already scrubbed")
	}
	entries := must[[]Entry](t)(s.Activity("", 20))
	redactions := 0
	for _, e := range entries {
		if e.Action == "redact" {
			redactions++
			if e.Revision == 1 || strings.Contains(e.Detail, "revision 1: 1 taken out") {
				t.Errorf("the log says version 1 was done while its copy still holds the text: %+v", e)
			}
		}
	}
	if redactions != 1 {
		t.Errorf("the new version's own line: %d redact lines, want 1", redactions)
	}

	// Run again, as the person would: it finishes, and is logged.
	s.crash = func(string) error { return nil }
	now := must[Page](t)(s.Get("notes/a"))
	if _, err := s.Redact(r.ID, 1, "A", "line one\n[redacted]\nline three", nil, nil, 1); err != nil {
		t.Fatal(err)
	}
	old, _, _ = readFile(s.root, revisionFile(r.ID, 1))
	if strings.Contains(string(old), "madeupsecretline") {
		t.Error("the second run left the old copy as it was")
	}
	if after := must[Page](t)(s.Get("notes/a")); after.Revision != now.Revision {
		t.Errorf("the second run made another version: %d, then %d", now.Revision, after.Revision)
	}
	found := false
	for _, e := range must[[]Entry](t)(s.Activity("", 20)) {
		found = found || e.Action == "redact" && e.Revision == 1 && strings.Contains(e.Detail, "revision 1: 1 taken out")
	}
	if !found {
		t.Error("the finished redaction of version 1 is not in the log")
	}
}
