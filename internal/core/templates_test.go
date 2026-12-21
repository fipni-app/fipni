package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/presets"
)

func TestBuiltInTemplatesRead(t *testing.T) {
	s := newService(t)
	for _, lang := range presets.Languages {
		for _, name := range presets.TemplateNames() {
			got, err := TemplateText(s.store.Access, name, lang)
			if err != nil || !got.BuiltIn || got.Name != name || got.Description == "" || !strings.HasPrefix(got.Text, "# ") ||
				strings.Contains(got.Text, "description:") {
				t.Errorf("%s in %s: %+v, %v", name, lang, got, err)
			}
		}
	}
	for name, tags := range map[string][]string{"decision": {"decision"}, "mistake": {"mistake"}, "how-to": {"how-to"}, "project": {"project"}} {
		if got, _ := TemplateText(s.store.Access, name, "es"); !slices.Equal(got.Tags, tags) {
			t.Errorf("%s tags: %v", name, got.Tags)
		}
	}
}

func TestParseTemplate(t *testing.T) {
	got, err := ParseTemplate("---\ndescription: A meeting.\ntags: [Meeting, notes, meeting]\n---\n# Meeting\n")
	if err != nil || got.Description != "A meeting." || !slices.Equal(got.Tags, []string{"meeting", "notes"}) || got.Text != "# Meeting\n" {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := ParseTemplate("# Just an outline\n"); err != nil || got.Text != "# Just an outline\n" || len(got.Tags) != 0 {
		t.Errorf("no info block: %+v, %v", got, err)
	}
	if _, err := ParseTemplate("---\ndescription: x\n# Outline\n"); err == nil || !strings.Contains(err.Error(), "no closing --- line") {
		t.Errorf("not closed: %v", err)
	}
	for why, text := range map[string]string{
		"unknown field":      "---\ndescription: x\nowner: bob\n---\n# Outline\n",
		"description lines":  "---\ndescription: \"one\\ntwo\"\n---\n# Outline\n",
		"description length": "---\ndescription: " + strings.Repeat("x", 201) + "\n---\n# Outline\n",
		"bad tag":            "---\ntags: [\"two words\"]\n---\n# Outline\n",
		"no outline":         "---\ndescription: x\n---\n  \n",
		"empty":              "",
	} {
		if _, err := ParseTemplate(text); err == nil {
			t.Errorf("%s: accepted", why)
		}
	}
	if _, err := ParseTemplate("---\ndescription: " + strings.Repeat("é", 200) + "\n---\n# Outline\n"); err != nil {
		t.Errorf("200 letters: %v", err)
	}
}

func TestThePersonsOwnTemplates(t *testing.T) {
	s := newService(t)
	a := s.store.Access
	text := "---\ndescription: Notes from a meeting.\ntags: [meeting]\n---\n# Meeting: <topic>\n"
	saved, err := SetTemplate(a, "meeting", text)
	if err != nil || saved.Version != 1 || saved.Text != text {
		t.Fatalf("%+v, %v", saved, err)
	}
	if saved, _ = SetTemplate(a, "meeting", text+"\n## Who came\n"); saved.Version != 2 {
		t.Errorf("version %d", saved.Version)
	}
	all, err := Templates(a, "en")
	var names []string
	for _, tpl := range all {
		names = append(names, tpl.Name)
	}
	if err != nil || !slices.Equal(names, []string{"decision", "how-to", "mistake", "project", "meeting"}) || all[4].BuiltIn {
		t.Errorf("%v, %v", names, err)
	}
	got, err := TemplateText(a, "meeting", "es")
	if err != nil || got.BuiltIn || got.Text != "# Meeting: <topic>\n\n## Who came\n" || !slices.Equal(got.Tags, []string{"meeting"}) {
		t.Errorf("%+v, %v", got, err)
	}
	// Refused: a built-in name, a bad name, a secret, too big, not text, a bad info block.
	for why, c := range map[string][2]string{
		"built-in name": {"decision", text},
		"bad name":      {"Meeting Notes", text},
		"secret":        {"x", "# Outline\n" + fakeSecret() + "\n"},
		"too big":       {"x", "# Outline\n" + strings.Repeat("x", MaxTemplateBytes)},
		"not text":      {"x", "# Outline\n\xff"},
		"info block":    {"x", "---\nowner: bob\n---\n# Outline\n"},
	} {
		if _, err := SetTemplate(a, c[0], c[1]); err == nil {
			t.Errorf("%s: accepted", why)
		}
	}
	if _, err := SetTemplate(a, "x", "# Outline\n"+fakeSecret()+"\n"); !errors.Is(err, ErrSecretLike) {
		t.Errorf("secret: %v", err)
	}
	if _, err := a.Template("x"); !errors.Is(err, store.ErrNoSuchTemplate) {
		t.Errorf("a refused template was saved: %v", err)
	}
	// Removing: one's own, not a built-in, not one that is not there.
	if err := RemoveTemplate(a, "decision"); !errors.Is(err, ErrInvalid) {
		t.Errorf("built-in: %v", err)
	}
	if err := RemoveTemplate(a, "meeting"); err != nil {
		t.Error(err)
	}
	if err := RemoveTemplate(a, "meeting"); !errors.Is(err, store.ErrNoSuchTemplate) {
		t.Errorf("twice: %v", err)
	}
	if _, err := TemplateText(a, "meeting", "en"); ErrorCode(err) != "not_found" {
		t.Errorf("after removing: %v", err)
	}
	// Every change is logged, as the person's.
	entries, _ := a.Activity(store.Person, 10)
	var actions []string
	for _, e := range entries {
		actions = append(actions, e.Action+" "+e.Path)
	}
	if want := []string{"template_remove meeting", "template_set meeting", "template_set meeting"}; !slices.Equal(actions, want) {
		t.Errorf("log: %v", actions)
	}
}

// Agents read templates with the right to read pages; lists leave out the
// outlines.
func TestAgentsReadTemplates(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	code, _, err := Invite(s.store.Access, store.Person, "secretsonly", time.Hour, false, []string{RightSecretNames})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
	all, err := s.Templates("alice", "en")
	if err != nil || len(all) != 4 || all[0].Text != "" || all[0].Description == "" {
		t.Errorf("%+v, %v", all, err)
	}
	got, err := s.Template("alice", "mistake", "es")
	if err != nil || !strings.HasPrefix(got.Text, "# Error:") {
		t.Errorf("%+v, %v", got, err)
	}
	_, err = s.Templates("secretsonly", "en")
	want(t, err, ErrNoRight)
	_, err = s.Template("secretsonly", "decision", "en")
	want(t, err, ErrNoRight)
	_, err = s.Template("alice", "nope", "en")
	want(t, err, store.ErrNoSuchTemplate)
}
