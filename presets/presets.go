// Package presets holds the rule packs and page templates that come with
// Fipni, in English and Spanish. They are built into the program, so it stays
// one file, and nobody can change them without building a new program.
package presets

import (
	"embed"
	"io/fs"
	"slices"
	"strings"
)

//go:embed rules/*/*.md templates/*/*.md
var files embed.FS

// Languages the packs are written in. Every pack is in each of them.
var Languages = []string{"en", "es"}

// RuleNames lists the built-in rule packs, sorted.
func RuleNames() []string { return names("rules") }

// IsRule says whether name is a built-in rule pack.
func IsRule(name string) bool { return slices.Contains(RuleNames(), name) }

// Rule returns a built-in pack's text in a language; a language Fipni does
// not have gets English. Every pack is in every language (a test checks).
func Rule(name, lang string) (string, bool) { return text("rules", name, lang) }

// TemplateNames lists the built-in page templates, sorted.
func TemplateNames() []string { return names("templates") }

// IsTemplate says whether name is a built-in page template.
func IsTemplate(name string) bool { return slices.Contains(TemplateNames(), name) }

// Template returns a built-in template's text in a language, as Rule does.
func Template(name, lang string) (string, bool) { return text("templates", name, lang) }

func names(kind string) []string {
	entries, err := fs.ReadDir(files, kind+"/en")
	if err != nil {
		panic(err) // the files are built in: the tests catch this before it ships
	}
	var out []string
	for _, e := range entries {
		out = append(out, strings.TrimSuffix(e.Name(), ".md"))
	}
	slices.Sort(out)
	return out
}

// text reads a preset. A name that is not one finds no file: the built-in
// files refuse any path that climbs out with "..".
func text(kind, name, lang string) (string, bool) {
	if !slices.Contains(Languages, lang) {
		lang = "en"
	}
	data, err := files.ReadFile(kind + "/" + lang + "/" + name + ".md")
	if err != nil {
		return "", false
	}
	return string(data), true
}
