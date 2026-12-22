package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestRulePacksAreSavedAndLogged(t *testing.T) {
	s := open(t, t.TempDir())
	clock(s)
	p := must[RulePack](t)(s.SetRulePack("mine", "# Mine\n- be kind\n"))
	if p.Name != "mine" || p.Text != "# Mine\n- be kind\n" || p.Version != 1 || p.Created.IsZero() {
		t.Errorf("saved: %+v", p)
	}
	p = must[RulePack](t)(s.SetRulePack("mine", "# Mine\n- be kinder\n"))
	if p.Version != 2 || p.Text != "# Mine\n- be kinder\n" {
		t.Errorf("replaced: %+v", p)
	}
	must[RulePack](t)(s.SetRulePack("another", "x"))
	if got := must[[]RulePack](t)(s.RulePacks()); len(got) != 2 || got[0].Name != "another" || got[1].Name != "mine" {
		t.Errorf("list: %+v", got)
	}
	_, err := s.RulePack("nope")
	wantErr(t, err, ErrNoSuchRulePack)

	if changed := must[bool](t)(s.UseRules("mine", "")); !changed {
		t.Error("turning on changed nothing")
	}
	if changed := must[bool](t)(s.UseRules("mine", "")); changed {
		t.Error("turning on twice changed something")
	}
	must[bool](t)(s.UseRules("mine", "bob"))
	must[bool](t)(s.UseRules("basics", "alice"))
	uses := must[[]RuleUse](t)(s.RuleUses())
	var got []string
	for _, u := range uses {
		got = append(got, u.Pack+"/"+u.Agent)
	}
	if want := []string{"mine/", "basics/alice", "mine/bob"}; !slices.Equal(got, want) {
		t.Errorf("uses: %v, want %v", got, want)
	}

	if err := s.StopRules("mine", ""); err != nil {
		t.Fatal(err)
	}
	wantErr(t, s.StopRules("mine", ""), ErrRulesNotOn)
	wantErr(t, s.StopRules("nope", "bob"), ErrRulesNotOn)

	// Removing a pack turns it off for everyone, in the same step.
	if _, err := s.RemoveRulePack("mine"); err != nil {
		t.Fatal(err)
	}
	_, err = s.RemoveRulePack("mine")
	wantErr(t, err, ErrNoSuchRulePack)
	if uses := must[[]RuleUse](t)(s.RuleUses()); len(uses) != 1 || uses[0].Pack != "basics" {
		t.Errorf("after remove: %+v", uses)
	}

	want := []string{"person rules_set ", "person rules_set ", "person rules_set ", "person rules_on every agent",
		"person rules_on bob", "person rules_on alice", "person rules_off every agent", "person rules_remove "}
	entries := must[[]Entry](t)(s.Activity("", 100))
	var log []string
	for i := len(entries) - 1; i >= 0; i-- {
		log = append(log, entries[i].Agent+" "+entries[i].Action+" "+entries[i].Detail)
	}
	if !slices.Equal(log, want) {
		t.Errorf("log:\n%q\nwant\n%q", log, want)
	}
	if entries[0].Path != "mine" {
		t.Errorf("the log does not name the pack: %+v", entries[0])
	}
}

// A data folder from before rule packs gets them, with none turned on.
func TestUpgradeAddsRulePacksTurnedOff(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Todo](t)(s.AddTodo(Todo{Title: "kept", CreatedBy: "alice"}, 10))
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; DROP TABLE templates; DROP TABLE redirects; ALTER TABLE agents DROP COLUMN last_session; DROP TABLE rule_packs; DROP TABLE rule_uses; PRAGMA user_version = 8")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	if uses := must[[]RuleUse](t)(s.RuleUses()); len(uses) != 0 {
		t.Errorf("the upgrade turned packs on: %+v", uses)
	}
	if packs := must[[]RulePack](t)(s.RulePacks()); len(packs) != 0 {
		t.Errorf("packs after upgrade: %+v", packs)
	}
	if list, total := must2(t)(s.Todos(TodoQuery{})); total != 1 || list[0].Title != "kept" {
		t.Errorf("to-dos after upgrade: %+v", list)
	}
}

// A data folder from before session starts were recorded keeps its agents,
// each with no session yet.
func TestUpgradeAddsLastSession(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if err := s.SaveInvite("old", "code-hash", time.Now().Add(time.Hour), false, "pages-read", "person"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem("code-hash", "key-hash"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; DROP TABLE templates; DROP TABLE redirects; ALTER TABLE agents DROP COLUMN last_session; PRAGMA user_version = 9")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	agents := must[[]Agent](t)(s.Agents())
	if len(agents) != 1 || agents[0].Name != "old" || !agents[0].HasKey || !agents[0].LastSession.IsZero() {
		t.Errorf("after upgrade: %+v", agents)
	}
	if previous := must[time.Time](t)(s.StartSession("old")); !previous.IsZero() {
		t.Errorf("first session: previous %v", previous)
	}
	if previous := must[time.Time](t)(s.StartSession("old")); previous.IsZero() {
		t.Error("the first session was not recorded")
	}
	_, err = s.StartSession("nobody")
	wantErr(t, err, ErrNoSuchAgent)
	// The store refuses a revoked agent by itself, whatever core checks.
	if _, err := s.Revoke("old"); err != nil {
		t.Fatal(err)
	}
	_, err = s.StartSession("old")
	wantErr(t, err, ErrNoSuchAgent)
}

// The store's own checks, in the same step as the save: the request must still
// be waiting and not expired, and the pack at the version it was asked from.
func TestApplyRulesProposal(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	ask := func(name string, version int) int64 {
		t.Helper()
		asked++
		p := must[Approval](t)(s.RequestApproval(Approval{Agent: "alice", Action: "propose_rules", Path: name, Revision: version,
			Change: fmt.Sprint(`{"n":`, asked, `}`)}, time.Hour, 20))
		return p.ID
	}
	first := ask("mine", 0)
	pack := must[RulePack](t)(s.ApplyRulesProposal(first, "mine", "# One\n", 0, "alice"))
	if pack.Version != 1 || pack.Text != "# One\n" {
		t.Errorf("%+v", pack)
	}
	_, err := s.ApplyRulesProposal(first, "mine", "# One\n", 0, "alice")
	wantErr(t, err, ErrRulesChanged) // the version is checked first
	_, err = s.ApplyRulesProposal(first, "mine", "# One\n", 1, "alice")
	wantErr(t, err, ErrNotWaiting)

	stale := ask("mine", 0)
	_, err = s.ApplyRulesProposal(stale, "mine", "# Two\n", 0, "alice")
	wantErr(t, err, ErrRulesChanged)
	late := ask("mine", 1)
	*now = now.Add(2 * time.Hour)
	_, err = s.ApplyRulesProposal(late, "mine", "# Two\n", 1, "alice")
	wantErr(t, err, ErrNotWaiting)
	if p := must[RulePack](t)(s.RulePack("mine")); p.Text != "# One\n" || p.Version != 1 {
		t.Errorf("changed: %+v", p)
	}
	if v := must[int](t)(s.RulePackVersion("none")); v != 0 {
		t.Errorf("version of none: %d", v)
	}
}
