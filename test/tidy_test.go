package test

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The tidy-up check (M12) through the real program, over REST. Run three
// ways (FIPNI_TEST_AI): what it finds by words is the same whether the AI
// helper is off, on, or on with its model unreachable; only the helper's own
// fields differ. And asking changes nothing: the log has no entry for it.
func TestTidyThroughTheProgram(t *testing.T) {
	fipni := build(t)
	dir := dataDir(t)
	server := start(t, fipni, dir)
	base := "The nightly backup runs at two and copies the data folder to the second disk every night.\n" +
		"If it fails, the health page shows the error the next morning, with what went wrong.\n" +
		"To run it again by hand, stop the timer, run the backup command, and check the log afterwards."
	fact := "The nightly backup keeps fourteen copies and removes older ones only after a new one is checked."
	for _, page := range []map[string]any{
		{"path": "backup/restart", "title": "Restart", "content": base},
		{"path": "notes/copy", "title": "Restart", "content": base + "\nOne more line about the second disk."},
		{"path": "disks", "title": "Disks", "content": "The second disk was replaced in November.\n" + fact +
			"\nSee [the restart](/backup/restart).", "sources": []map[string]string{{"from": "the manual", "checked": "2020-01-01"}}},
		{"path": "checklist", "title": "Checklist", "content": "Update the system on Sundays and reboot if the kernel changed.\n" + fact},
	} {
		if status, body, err := server.request("POST", "/api/v1/pages", page); err != nil || status != 201 {
			t.Fatalf("write %v: %d %v %v", page["path"], status, body, err)
		}
	}
	waitUntilCounted(t, server, "/api/v1/search?q=backup")
	_, before, err := server.request("GET", "/api/v1/activity", nil)
	if err != nil {
		t.Fatal(err)
	}

	status, got, err := server.request("GET", "/api/v1/tidy", nil)
	if err != nil || status != 200 {
		t.Fatalf("tidy: %d %v %v", status, got, err)
	}
	pathOf := func(p any) string { return p.(map[string]any)["path"].(string) }
	var orphans, byWords, facts, old []string
	for _, o := range got["orphans"].([]any) {
		orphans = append(orphans, pathOf(o))
	}
	for _, n := range got["near_copies"].([]any) {
		pair := n.(map[string]any)
		if pair["by_words"] == true {
			byWords = append(byWords, fmt.Sprintf("%s %s %v", pathOf(pair["a"]), pathOf(pair["b"]), pair["words"]))
		}
	}
	for _, f := range got["facts_twice"].([]any) {
		fact := f.(map[string]any)
		for _, p := range fact["pages"].([]any) {
			facts = append(facts, pathOf(p))
		}
		facts = append(facts, fmt.Sprint(fact["wordings"]))
	}
	for _, o := range got["old_sources"].([]any) {
		old = append(old, pathOf(o.(map[string]any)["page"]))
	}
	want := []string{"backup/restart notes/copy 0.893"}
	if !slices.Equal(orphans, []string{"notes/copy", "disks", "checklist"}) || !slices.Equal(byWords, want) ||
		!slices.Equal(facts, []string{"checklist", "disks", "[" + fact + "]"}) || !slices.Equal(old, []string{"disks"}) ||
		got["boilerplate_total"] != 0.0 {
		t.Errorf("found:\norphans %v\nnear copies by words %v\nfacts %v\nold sources %v", orphans, byWords, facts, old)
	}

	// The helper's own part depends on the mode.
	switch aiMode {
	case "", "off":
		if got["by_meaning"] != false || got["meaning_waiting"] != 0.0 || len(got["near_copies"].([]any)) != 1 {
			t.Errorf("off: %v %v %v", got["by_meaning"], got["meaning_waiting"], got["near_copies"])
		}
	case "fake":
		if got["by_meaning"] != true || got["meaning_waiting"] != 0.0 {
			t.Errorf("fake: %v %v", got["by_meaning"], got["meaning_waiting"])
		}
	case "unreachable":
		// Nothing is ever counted, and the words' results come all the same.
		if got["by_meaning"] != true || got["meaning_waiting"] != 4.0 {
			t.Errorf("unreachable: %v %v", got["by_meaning"], got["meaning_waiting"])
		}
	}
	t.Logf("%s: %d near copies, by meaning %v, waiting %v", cmp.Or(aiMode, "off"), len(got["near_copies"].([]any)),
		got["by_meaning"], got["meaning_waiting"])

	_, after, err := server.request("GET", "/api/v1/activity", nil)
	if err != nil || fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("asking left something in the log:\nbefore %v\nafter  %v", before, after)
	}
	if !strings.HasPrefix(got["note"].(string), "This only reports") {
		t.Errorf("note: %v", got["note"])
	}

	// The person's side, with the real program while the server runs: "fipni
	// tidy" lists the near copy with its code; "fipni tidy dismiss" hides it
	// from agents too, who see only the count; "fipni tidy undismiss" shows it
	// again. Both are in the log as "person".
	out, err := command(fipni, "tidy", "--data", dir)
	code := regexp.MustCompile(`n-[0-9a-f]{8}(  "backup/restart" and "notes/copy")`).FindStringSubmatch(out)
	if err != nil || code == nil || !strings.Contains(out, "Facts written twice, on 2 to 4 pages (1)") {
		t.Fatalf("fipni tidy: %v\n%s", err, out)
	}
	near := strings.TrimSuffix(code[0], code[1])
	if out, err := command(fipni, "tidy", "--data", dir, "dismiss", near); err != nil || !strings.HasPrefix(out, "Dismissed "+near+" (near copy") {
		t.Fatalf("dismiss: %v %s", err, out)
	}
	nearByWords := func() (int, any) {
		_, got, err := server.request("GET", "/api/v1/tidy", nil)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, pair := range got["near_copies"].([]any) {
			if pair.(map[string]any)["by_words"] == true {
				n++
			}
		}
		return n, got["dismissed"]
	}
	if n, dismissed := nearByWords(); n != 0 || dismissed != 1.0 {
		t.Errorf("after dismissing: %d near copies by words, dismissed %v", n, dismissed)
	}
	if out, _ := command(fipni, "tidy", "--data", dir); !strings.Contains(out, "Dismissed, and still hidden: 1") || strings.Contains(out, near) {
		t.Errorf("fipni tidy after dismissing:\n%s", out)
	}
	if out, err := command(fipni, "tidy", "--data", dir, "undismiss", near); err != nil || !strings.HasPrefix(out, near+" (near copy") {
		t.Fatalf("undismiss: %v %s", err, out)
	}
	if n, dismissed := nearByWords(); n != 1 || dismissed != 0.0 {
		t.Errorf("after undismissing: %d near copies by words, dismissed %v", n, dismissed)
	}
	if out, err := command(fipni, "log", "--data", dir, "--agent", "person"); err != nil ||
		!strings.Contains(out, "tidy_dismiss \""+near+"\"") || !strings.Contains(out, "tidy_undismiss \""+near+"\"") {
		t.Errorf("log: %v\n%s", err, out)
	}
}
