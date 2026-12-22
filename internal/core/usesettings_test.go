package core

import (
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// New settings count from the next request, with no restart: what waits for
// approval, the kill switch, the depth warning, the brake and the trusted proxies.
func TestUseSettings(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "a/b/page", Title: "T", Content: "one"}); err != nil {
		t.Fatal(err)
	}
	change := func(edit func(*config.Config)) {
		c := s.Settings()
		edit(&c)
		s.UseSettings(c)
	}
	text := "two"
	edit := func(who string) error {
		p, err := s.Read(who, "a/b/page")
		if err != nil {
			t.Fatal(err)
		}
		text += "."
		_, err = s.Update(who, "a/b/page", p.Revision, store.Change{Content: &text})
		return err
	}
	want(t, edit("bob"), ErrApprovalNeeded)
	change(func(c *config.Config) { c.ApprovalFor = config.ApprovalNothing })
	want(t, edit("bob"), nil)
	change(func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })
	want(t, edit("alice"), ErrApprovalNeeded)
	change(func(c *config.Config) { c.ApprovalFor = config.ApprovalOthersPages })
	want(t, edit("alice"), nil)

	if p, err := s.Read("alice", "a/b/page"); err != nil || len(p.Warnings) != 0 {
		t.Errorf("%+v %v", p.Warnings, err)
	}
	change(func(c *config.Config) { c.DepthWarning = 2 })
	if p, err := s.Read("alice", "a/b/page"); err != nil || len(p.Warnings) != 1 || p.Warnings[0].Code != WarningDepth {
		t.Errorf("no depth warning at 2 folders: %+v %v", p.Warnings, err)
	}

	if len(s.TrustedProxies()) != 0 {
		t.Error("a trusted proxy by default")
	}
	change(func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.1"} })
	if p := s.TrustedProxies(); len(p) != 1 || p[0].String() != "10.0.0.1/32" {
		t.Errorf("trusted proxies: %v", p)
	}

	change(func(c *config.Config) { c.AgentsMayStop = false })
	_, err := s.Stop("bob")
	want(t, err, ErrForbidden)
	change(func(c *config.Config) { c.BrakeChanges = 1 })
	want(t, edit("alice"), ErrPaused)
}
