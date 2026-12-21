package cli

import (
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// tidyCommand is "fipni tidy [--all] [--kind KIND] [dismiss CODE ... |
// undismiss CODE ...]" (M12; --all and --kind M13; several codes M14).
// Without a word it runs the tidy-up check and lists every warning with a
// code, at most 50 of each kind, or every one with --all, or one kind with
// --kind; dismiss hides those the person says are fine, until what each is
// about changes; undismiss shows them again. With one wrong code, neither
// changes anything. Only a person runs these: no agent door can dismiss. It
// opens only the database and Fipni's saved copies of pages, so it works while
// the server runs. Paths are always valid page paths; to-do titles, sources
// and sentences were written by agents, so they are quoted with %q, which
// makes them safe for the terminal.
func (e env) tidyCommand(args []string) int {
	// As for "fipni rules": the word and codes may come before or after the
	// options; --data and --kind take a value.
	var options, words []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			words = append(words, args[i])
			continue
		}
		options = append(options, args[i])
		if name := strings.TrimLeft(args[i], "-"); (name == "data" || name == "kind") && i+1 < len(args) {
			options = append(options, args[i+1])
			i++
		}
	}
	all, kind := false, ""
	dir, words, ok := e.parse("tidy", append(options, words...), len(words), func(f *flag.FlagSet) {
		f.BoolVar(&all, "all", false, "")
		f.StringVar(&kind, "kind", "", "")
	})
	if !ok {
		return exitUsage
	}
	sections := []struct {
		kind  string
		print func(core.TidyReport)
	}{
		{core.TidyOrphan, func(r core.TidyReport) { e.tidyOrphans(r, all) }}, {core.TidyNearCopy, e.tidyNear},
		{core.TidyStaleTodo, e.tidyStale}, {core.TidyOldSource, e.tidySources}, {core.TidyMissingQuote, e.tidyQuotes},
		{core.TidyFactTwice, e.tidyFacts}, {core.TidyBoilerplate, e.tidyBoilerplate},
	}
	kindKnown := kind == ""
	for _, section := range sections {
		kindKnown = kindKnown || section.kind == kind
	}
	word := ""
	if len(words) > 0 {
		word = words[0]
	}
	takesCodes := word == "dismiss" || word == "undismiss"
	if (takesCodes && len(words) < 2) || (!takesCodes && len(words) > 0) || !kindKnown || (takesCodes && (all || kind != "")) {
		fmt.Fprintln(e.stderr, e.text.T("tidy_usage"))
		return exitUsage
	}
	settings, err := config.Load(dir)
	if err != nil {
		return e.failed(err)
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	now := time.Now()

	switch word {
	case "dismiss":
		done, err := core.DismissTidy(a, dir, settings, words[1:], now)
		if err != nil {
			return e.failed(err)
		}
		for _, got := range done {
			if got.Already {
				e.say("tidy_already", got.Code)
				continue
			}
			message := "tidy_dismissed_now"
			if got.Lasting {
				message = "tidy_dismissed_lasting"
			} else if got.Kind == core.TidyFactTwice {
				message = "tidy_dismissed_fact"
			} else if got.Kind == core.TidyMissingQuote {
				message = "tidy_dismissed_quote"
			} else if got.Kind == core.TidyOldSource {
				message = "tidy_dismissed_source"
			}
			e.say(message, got.Code, e.text.T("tidy_kind_"+got.Kind), got.About)
		}
		return exitOK
	case "undismiss":
		done, err := core.UndismissTidy(a, words[1:])
		if err != nil {
			return e.failed(err)
		}
		for _, got := range done {
			e.say("tidy_undismissed", got.Code, e.text.T("tidy_kind_"+got.Kind), got.About)
		}
		return exitOK
	}

	person := core.PersonTidyOf
	if all {
		person = core.PersonTidyAll
	}
	r, err := person(a, dir, settings, now)
	if err != nil {
		return e.failed(err)
	}
	e.say("tidy_header")
	if r.Meaning {
		e.say("tidy_meaning_on", r.MeaningWaiting)
	}
	for _, section := range sections {
		if kind == "" || kind == section.kind {
			fmt.Fprintln(e.stdout)
			section.print(r)
		}
	}

	fmt.Fprintln(e.stdout)
	if r.Dismissed > 0 {
		e.say("tidy_dismissed", r.Dismissed)
	}
	e.say("tidy_next")
	e.say("tidy_all_hint")
	return exitOK
}

// tidyOrphans lists the orphans: folder lines first, each followed by all
// its pages with --all, then the pages alone.
func (e env) tidyOrphans(r core.TidyReport, all bool) {
	if r.OrphanFoldersTotal == 0 {
		e.say("tidy_orphans", r.OrphansTotal)
	} else {
		e.say("tidy_orphans_folders", r.OrphansTotal, r.OrphanFoldersTotal, r.OrphansAloneTotal)
	}
	for _, f := range r.OrphanFolders {
		e.say("tidy_orphan_folder_line", f.Code(), f.Folder+"/", len(f.Pages), f.InFolder, e.pathList(f.Examples()))
		if all {
			for _, o := range f.Pages {
				e.say("tidy_orphan_in_folder", core.OrphanCode(o), o.Path, e.when(o.Updated))
			}
		}
	}
	for _, o := range r.Orphans {
		e.say("tidy_orphan_line", core.OrphanCode(o), o.Path, e.when(o.Updated))
	}
	e.more(len(r.OrphanFolders)+len(r.Orphans), r.OrphanFoldersTotal+r.OrphansAloneTotal)
}

func (e env) tidyNear(r core.TidyReport) {
	e.say("tidy_near", r.NearCopiesTotal)
	for _, n := range r.NearCopies {
		how := []string{e.text.T("tidy_near_words", n.Words)}
		if n.ByMeaning {
			how = append(how, e.text.T("tidy_near_meaning", n.Meaning))
		}
		e.say("tidy_near_line", n.Code(), n.A.Path, n.B.Path, strings.Join(how, "; "))
	}
	e.more(len(r.NearCopies), r.NearCopiesTotal)
}

func (e env) tidyStale(r core.TidyReport) {
	e.say("tidy_stale", r.TodoStaleDays, r.StaleTodosTotal)
	for _, t := range r.StaleTodos {
		e.say("tidy_stale_line", t.Code(), t.ID, t.Title, e.text.T("todo_state_"+t.State), t.Days)
	}
	e.more(len(r.StaleTodos), r.StaleTodosTotal)
}

func (e env) tidySources(r core.TidyReport) {
	e.say("tidy_sources", r.SourceMaxAgeDays, r.OldSourcesTotal)
	for _, o := range r.OldSources {
		e.say("tidy_source_line", o.Code(), o.Page.Path, o.Source.From, o.Source.Checked, o.Days)
	}
	e.more(len(r.OldSources), r.OldSourcesTotal)
}

func (e env) tidyQuotes(r core.TidyReport) {
	e.say("tidy_quotes", r.MissingQuotesTotal)
	for _, q := range r.MissingQuotes {
		line := "tidy_quote_line"
		if q.InTrash {
			line = "tidy_quote_line_trash"
		}
		e.say(line, q.Code(), q.Page.Path, q.Source.From, q.Source.Quote)
	}
	e.more(len(r.MissingQuotes), r.MissingQuotesTotal)
}

func (e env) tidyFacts(r core.TidyReport) {
	e.say("tidy_facts", core.BoilerplateAt-1, r.FactsTwiceTotal)
	for _, f := range r.FactsTwice {
		if f.WordingsTotal == 1 {
			e.say("tidy_fact_line_same", f.Code(), len(f.Pages), e.pathList(f.Pages))
		} else {
			e.say("tidy_fact_line", f.Code(), len(f.Pages), e.pathList(f.Pages), f.WordingsTotal, f.LeastAlike)
		}
		for _, w := range f.Wordings {
			e.say("tidy_fact_sentence", w)
		}
		if more := f.WordingsTotal - len(f.Wordings); more > 0 {
			e.say("tidy_fact_more_wordings", more)
		}
	}
	e.more(len(r.FactsTwice), r.FactsTwiceTotal)
}

func (e env) tidyBoilerplate(r core.TidyReport) {
	e.say("tidy_boilerplate", core.BoilerplateAt, r.BoilerplateTotal)
	for _, b := range r.Boilerplate {
		if b.WordingsTotal == 1 {
			e.say("tidy_boilerplate_line", b.Code(), len(b.Pages), e.pathList(b.Examples()))
		} else {
			e.say("tidy_boilerplate_wordings", b.Code(), len(b.Pages), b.WordingsTotal, e.pathList(b.Examples()))
		}
		e.say("tidy_fact_sentence", b.Wording)
	}
	e.more(len(r.Boilerplate), r.BoilerplateTotal)
}

// pathList is pages' paths, each in quotes, as a list: "a", "b" and "c".
func (e env) pathList(pages []store.Record) string {
	var quoted []string
	for _, p := range pages {
		quoted = append(quoted, fmt.Sprintf("%q", p.Path))
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return e.text.T("tidy_and", strings.Join(quoted[:len(quoted)-1], ", "), quoted[len(quoted)-1])
}

// more says how many a list left out.
func (e env) more(shown, total int) {
	if total > shown {
		e.say("tidy_more", total-shown)
	}
}
