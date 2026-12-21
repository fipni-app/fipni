package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// templatesCommand is "fipni templates [show NAME | set NAME | remove NAME]".
// Page templates are outlines agents fill in; only a person changes them,
// and only here. It opens only the database, so it works while the server
// runs.
func (e env) templatesCommand(args []string) int {
	// As for "fipni rules": the word and name may come before or after
	// --data, which takes a value.
	var options, words []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			words = append(words, args[i])
			continue
		}
		options = append(options, args[i])
		if strings.TrimLeft(args[i], "-") == "data" && i+1 < len(args) {
			options = append(options, args[i+1])
			i++
		}
	}
	dir, names, ok := e.parse("templates", append(options, words...), len(words))
	if !ok {
		return exitUsage
	}
	word := ""
	if len(names) > 0 {
		word, names = names[0], names[1:]
	}
	wanted, known := map[string]int{"": 0, "show": 1, "set": 1, "remove": 1}[word]
	if !known || len(names) != wanted {
		fmt.Fprintln(e.stderr, e.text.T("templates_usage"))
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	lang := e.text.Lang()
	switch word {
	case "show":
		t, err := core.TemplateText(a, names[0], lang)
		if err != nil {
			return e.failed(err)
		}
		kind := "templates_show_own"
		if t.BuiltIn {
			kind = "templates_show_builtin"
		}
		e.say(kind, names[0], e.tagList(t.Tags))
		if t.Description != "" {
			fmt.Fprintln(e.stdout, "  "+visible(t.Description))
		}
		fmt.Fprintln(e.stdout)
		for _, line := range strings.Split(strings.TrimRight(t.Text, "\n"), "\n") {
			fmt.Fprintln(e.stdout, "  | "+visible(line))
		}
		return exitOK
	case "set":
		return e.setTemplate(a, names[0])
	case "remove":
		if err := core.RemoveTemplate(a, names[0]); err != nil {
			return e.failed(err)
		}
		e.say("templates_removed", names[0])
		return exitOK
	}
	return e.listTemplates(a, lang)
}

func (e env) listTemplates(a *store.Access, lang string) int {
	all, err := core.Templates(a, lang)
	if err != nil {
		return e.failed(err)
	}
	e.say("templates_header")
	for _, t := range all {
		kind := "templates_own"
		if t.BuiltIn {
			kind = "templates_builtin"
		}
		e.say("templates_line", t.Name, e.text.T(kind), e.tagList(t.Tags), visible(t.Description))
	}
	e.say("templates_next")
	return exitOK
}

func (e env) setTemplate(a *store.Access, name string) int {
	if f, ok := e.stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprintln(e.stderr, e.text.T("templates_reading", name))
		}
	}
	data, err := io.ReadAll(io.LimitReader(e.stdin, core.MaxTemplateBytes+1))
	if err != nil {
		return e.failed(err)
	}
	t, err := core.SetTemplate(a, name, string(data))
	if err != nil {
		return e.failed(err)
	}
	e.say("templates_saved", t.Name, t.Version, len(t.Text))
	return exitOK
}
