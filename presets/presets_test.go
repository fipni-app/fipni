package presets

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTheBuiltInPacks(t *testing.T) {
	if got := strings.Join(RuleNames(), " "); got != "basics careful cleanup handoffs" {
		t.Errorf("packs: %s", got)
	}
	for _, name := range RuleNames() {
		if !IsRule(name) {
			t.Errorf("%s is not a pack", name)
		}
		texts := map[string]string{}
		for _, lang := range Languages {
			text, ok := Rule(name, lang)
			if !ok || !utf8.ValidString(text) || !strings.HasPrefix(text, "# ") {
				t.Errorf("%s in %s: %v %.40q", name, lang, ok, text)
			}
			// Every agent pays for these at every session start: keep them short.
			if len(text) > 2048 {
				t.Errorf("%s in %s is %d bytes", name, lang, len(text))
			}
			texts[lang] = text
		}
		if texts["en"] == texts["es"] {
			t.Errorf("%s is not translated", name)
		}
		// Each language has the same number of rules.
		if strings.Count(texts["en"], "\n- ") != strings.Count(texts["es"], "\n- ") {
			t.Errorf("%s: the languages have different numbers of rules", name)
		}
	}
	if text, _ := Rule("basics", "fr"); !strings.HasPrefix(text, "# Basics") {
		t.Errorf("an unknown language does not get English: %.20q", text)
	}
	for _, bad := range []string{"", "nope", "../en/basics", "basics.md"} {
		if _, ok := Rule(bad, "en"); ok || IsRule(bad) {
			t.Errorf("%q is a pack", bad)
		}
	}
}

// The cleanup pack (M12) is how agents work through the tidy-up check. In
// every language it names the check at both doors, says to wait for the
// person's yes before changing anything, says only the person dismisses a
// warning, and points lessons to propose_rules. It also says to run the
// check only when the person asks (the maintainer's choice), so it costs no tokens
// otherwise. For a missing quote (M14) it says to put the agent's own page
// right, and never to change the page the quote names so that it matches.
func TestTheCleanupPack(t *testing.T) {
	asks := map[string][]string{
		"en": {"only when your person asks", "wait for their yes", "This holds for your own pages too", "only they can hide it",
			"\n- A missing quote: read the page it names.", "copy its exact words", "check whether your fact still holds, and fix your page",
			"in the trash, name a page in use, or say where else", "Never change the page it names just to make the quote match."},
		"es": {"solo cuando la persona para la que trabajas pida", "espera su sí", "Vale también para tus propias páginas", "solo ella puede ocultarlo",
			"\n- Una cita que no está: lee la página que nombra.", "copia sus palabras exactas", "comprueba si tu dato sigue valiendo y corrige tu página",
			"en la papelera, nombra una página en uso, o di de qué otro sitio", "Nunca cambies la página que nombra solo para que la cita coincida."},
	}
	for _, lang := range Languages {
		text, ok := Rule("cleanup", lang)
		if !ok {
			t.Fatalf("no cleanup pack in %s", lang)
		}
		for _, want := range append([]string{"`tidy_check`", "`GET /api/v1/tidy`", "`fipni tidy dismiss`", "`propose_rules`", "`checked`"}, asks[lang]...) {
			if !strings.Contains(text, want) {
				t.Errorf("cleanup in %s does not say %q", lang, want)
			}
		}
	}
}

// Every language has the same packs, no more and no fewer.
func TestEveryLanguageHasEveryPack(t *testing.T) {
	for _, lang := range Languages {
		entries, err := fs.ReadDir(files, "rules/"+lang)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, strings.TrimSuffix(e.Name(), ".md"))
		}
		if !slices.Equal(names, RuleNames()) {
			t.Errorf("%s has %v, want %v", lang, names, RuleNames())
		}
	}
}

func TestTheBuiltInTemplates(t *testing.T) {
	if got := strings.Join(TemplateNames(), " "); got != "decision how-to mistake project" {
		t.Errorf("templates: %s", got)
	}
	for _, name := range TemplateNames() {
		if !IsTemplate(name) || IsRule(name) {
			t.Errorf("%s: template %v, rule %v", name, IsTemplate(name), IsRule(name))
		}
		texts := map[string]string{}
		for _, lang := range Languages {
			text, ok := Template(name, lang)
			if !ok || !utf8.ValidString(text) || !strings.HasPrefix(text, "---\ndescription: \"") || !strings.Contains(text, "\ntags: [") {
				t.Errorf("%s in %s: %v %.60q", name, lang, ok, text)
			}
			if len(text) > 2048 {
				t.Errorf("%s in %s is %d bytes", name, lang, len(text))
			}
			texts[lang] = text
		}
		if texts["en"] == texts["es"] {
			t.Errorf("%s is not translated", name)
		}
		// The same sections, and the same tags, in every language.
		if strings.Count(texts["en"], "\n## ") != strings.Count(texts["es"], "\n## ") {
			t.Errorf("%s: the languages have different sections", name)
		}
		tags := func(s string) string {
			_, rest, _ := strings.Cut(s, "\ntags: ")
			line, _, _ := strings.Cut(rest, "\n")
			return line
		}
		if tags(texts["en"]) != tags(texts["es"]) {
			t.Errorf("%s: tags differ: %s, %s", name, tags(texts["en"]), tags(texts["es"]))
		}
	}
	if text, _ := Template("decision", "fr"); !strings.Contains(text, "# Decision:") {
		t.Errorf("an unknown language does not get English: %.60q", text)
	}
	for _, bad := range []string{"", "nope", "../en/decision", "decision.md", "basics"} {
		if _, ok := Template(bad, "en"); ok || IsTemplate(bad) {
			t.Errorf("%q is a template", bad)
		}
	}
}

func TestEveryLanguageHasEveryTemplate(t *testing.T) {
	for _, lang := range Languages {
		entries, err := fs.ReadDir(files, "templates/"+lang)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, strings.TrimSuffix(e.Name(), ".md"))
		}
		if !slices.Equal(names, TemplateNames()) {
			t.Errorf("%s has %v", lang, names)
		}
	}
}

// A built-in rule pack hides a person's own pack of the same name, made before
// the upgrade that adds it: agents who had the person's pack on get the
// built-in one instead, and "fipni rules show" and "fipni rules remove" no
// longer reach the person's text. No release has done that yet (M13 adds no
// pack), so the program does not handle it (the maintainer's decision,
// 2026-12-15). This list makes adding a pack a choice made on purpose:
// the release that adds one first handles a person's pack of that name, then
// changes this list.
func TestAddingABuiltInPackIsDoneOnPurpose(t *testing.T) {
	known := []string{"basics", "careful", "cleanup", "handoffs"}
	if got := RuleNames(); !slices.Equal(got, known) {
		t.Errorf("the built-in rule packs are %v, not %v. A new one hides a person's own pack of the same name "+
			"after the upgrade: handle that first, then change this list.", got, known)
	}
}

// The decision template says how to mark the decision it replaces (M14).
func TestTheDecisionTemplateSaysHowToReplaceOne(t *testing.T) {
	for lang, want := range map[string]string{"en": "**Replaced 2026-12-19:** [the new decision](/", "es": "**Sustituido el 2026-12-19:** [la decisión nueva](/"} {
		if text, _ := Template("decision", lang); !strings.Contains(text, want) {
			t.Errorf("%s does not say %q", lang, want)
		}
	}
}
