package core

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/presets"
)

// Page templates are ready-made outlines for one kind of page. Agents read
// them and fill them in; nothing makes a page follow one. Only a person
// changes them, with "fipni templates": the functions that do are not methods
// of Service, take the database directly, and are never named by the code
// agents reach (a test checks).

// MaxTemplateBytes is the largest template, info block included.
const MaxTemplateBytes = 32 << 10

const maxTemplateDescription = 200

// TemplateInfo is a template as agents and the person see it.
type TemplateInfo struct {
	Name        string
	Description string   // one line, from the info block
	Tags        []string // the tags pages made from it should have
	BuiltIn     bool
	Text        string // the outline itself, without the info block
}

// ParseTemplate reads a template: an optional info block between "---"
// lines, with description and tags, then the outline in Markdown.
func ParseTemplate(text string) (TemplateInfo, error) {
	var out TemplateInfo
	body := text
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		info, after, found := strings.Cut(rest, "\n---\n")
		if !found {
			return out, invalid("err_template_no_close")
		}
		var head struct {
			Description string   `yaml:"description"`
			Tags        []string `yaml:"tags"`
		}
		decoder := yaml.NewDecoder(bytes.NewReader([]byte(info)))
		decoder.KnownFields(true)
		if err := decoder.Decode(&head); err != nil {
			return out, invalid("err_template_info", err)
		}
		out.Description, out.Tags, body = head.Description, head.Tags, after
	}
	if utf8.RuneCountInString(out.Description) > maxTemplateDescription ||
		strings.ContainsFunc(out.Description, func(r rune) bool { return unicode.IsControl(r) || r == ' ' || r == ' ' }) {
		return out, invalid("err_template_description", maxTemplateDescription)
	}
	tags, err := store.NormalizeTags(out.Tags)
	if err != nil {
		return out, err
	}
	out.Tags = tags
	if strings.TrimSpace(body) == "" {
		return out, invalid("err_template_no_outline")
	}
	out.Text = body
	return out, nil
}

func validTemplateName(name string) error {
	if !store.ValidName(name) {
		return invalid("err_template_name", name)
	}
	return nil
}

func checkTemplateText(text string) error {
	if len(text) > MaxTemplateBytes {
		return invalid("err_template_size")
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return invalid("err_template_text")
	}
	if found := FindSecrets("template", text); len(found) > 0 {
		return &SecretFound{found}
	}
	_, err := ParseTemplate(text)
	return err
}

// SetTemplate saves one of the person's own templates, new or replacing one.
// A built-in template's name cannot be used: built-in ones cannot be changed.
func SetTemplate(a *store.Access, name, text string) (store.Template, error) {
	if err := validTemplateName(name); err != nil {
		return store.Template{}, err
	}
	if presets.IsTemplate(name) {
		return store.Template{}, invalid("err_template_builtin", name)
	}
	if err := checkTemplateText(text); err != nil {
		return store.Template{}, err
	}
	return a.SetTemplate(name, text)
}

// RemoveTemplate deletes one of the person's own templates. Built-in ones
// cannot be removed.
func RemoveTemplate(a *store.Access, name string) error {
	if presets.IsTemplate(name) {
		return invalid("err_template_builtin_remove", name)
	}
	return a.RemoveTemplate(name)
}

// Templates lists every template, built-in ones first (in the language
// asked for), then the person's own.
func Templates(a *store.Access, lang string) ([]TemplateInfo, error) {
	out := []TemplateInfo{}
	for _, name := range presets.TemplateNames() {
		t, err := TemplateText(a, name, lang)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	own, err := a.Templates()
	if err != nil {
		return nil, err
	}
	for _, p := range own {
		t, err := ParseTemplate(p.Text)
		if err != nil {
			return nil, i18n.Err("err_template_named", p.Name, err)
		}
		t.Name = p.Name
		out = append(out, t)
	}
	return out, nil
}

// TemplateText returns one template, built in (in the language asked for)
// or the person's own.
func TemplateText(a *store.Access, name, lang string) (TemplateInfo, error) {
	text, builtIn := presets.Template(name, lang)
	if !builtIn {
		p, err := a.Template(name)
		if err != nil {
			return TemplateInfo{}, err
		}
		text = p.Text
	}
	t, err := ParseTemplate(text)
	if err != nil {
		return TemplateInfo{}, i18n.Err("err_template_named", name, err)
	}
	t.Name, t.BuiltIn = name, builtIn
	return t, nil
}

// Templates lists the templates an agent can use, without their outlines.
func (s *Service) Templates(who, lang string) ([]TemplateInfo, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return nil, err
	}
	all, err := Templates(s.store.Access, lang)
	for i := range all {
		all[i].Text = ""
	}
	return all, err
}

// Template returns one template in full, for an agent to fill in.
func (s *Service) Template(who, name, lang string) (TemplateInfo, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return TemplateInfo{}, err
	}
	return TemplateText(s.store.Access, name, lang)
}
