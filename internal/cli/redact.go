package cli

import (
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// lineList collects --line, which may be given more than once.
type lineList []int

func (l *lineList) String() string { return fmt.Sprint(*l) }

func (l *lineList) Set(text string) error {
	for _, part := range strings.Split(text, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 {
			return i18n.Err("err_redact_line", part)
		}
		*l = append(*l, n)
	}
	return nil
}

// redact is "fipni redact [--revision N] [--line N] [--yes] PATH|ID": take
// secret-like text out of a page's saved versions. Without --yes it only shows
// what it would take out. What it shows says where, never what.
func (e env) redact(args []string) int {
	var revision int
	var lines, sources lineList
	var yes bool
	dir, rest, ok := e.parse("redact", args, 1, func(f *flag.FlagSet) {
		f.IntVar(&revision, "revision", 0, "")
		f.Var(&lines, "line", "")
		f.Var(&sources, "source", "")
		f.BoolVar(&yes, "yes", false, "")
	})
	if !ok || revision < 0 {
		fmt.Fprintln(e.stderr, e.text.T("redact_usage"))
		return exitUsage
	}
	s, err := openExisting(dir)
	if err != nil {
		return e.failed(err)
	}
	defer s.Close()

	// Looked up first: after the redaction they no longer wait. No agent can add
	// one in between, as the server is stopped.
	page, err := s.Find(rest[0])
	if err != nil {
		return e.failed(err)
	}
	waiting, err := core.WaitingEdits(s, page.ID)
	if err != nil {
		return e.failed(err)
	}
	do := core.PlanRedact
	if yes {
		do = core.Redact
	}
	record, steps, err := do(s, rest[0], revision, lines, sources)
	if err != nil {
		return e.failed(err)
	}
	if len(steps) == 0 {
		if yes {
			e.say("redact_nothing_left", record.Path)
			e.sayRequests("redact_requests", waiting)
			return e.sayCopiesNotRedacted(s)
		}
		e.say("redact_nothing", record.Path)
		return exitOK
	}
	e.say("redact_plan", record.Path, record.ID)
	for _, step := range steps {
		var where []string
		for _, f := range step.Findings {
			if f.Field == "sources" {
				where = append(where, e.text.T("redact_finding_source", f.Line, e.text.T("secret_kind_"+f.Kind)))
				continue
			}
			if f.Field == "tags" {
				where = append(where, e.text.T("redact_finding_tag", f.Line, e.text.T("secret_kind_"+f.Kind)))
				continue
			}
			where = append(where, e.text.T("redact_finding", f.Line, e.text.T("secret_kind_"+f.Kind), e.text.T("field_"+f.Field)))
		}
		for _, line := range step.Lines {
			where = append(where, e.text.T("redact_line", line))
		}
		for _, n := range step.Sources {
			where = append(where, e.text.T("redact_source", n))
		}
		fmt.Fprintf(e.stdout, "  %s\n", e.text.T("redact_revision", step.Revision, strings.Join(where, "; ")))
		if step.Current {
			fmt.Fprintf(e.stdout, "    %s\n", e.text.T("redact_current", step.Revision+1))
		}
	}
	e.sayRequests("redact_requests", waiting)
	if !yes {
		// The command to do it, exactly: options first, as the program reads them.
		command := "fipni redact"
		if revision > 0 {
			command += fmt.Sprintf(" --revision %d", revision)
		}
		for _, line := range lines {
			command += fmt.Sprintf(" --line %d", line)
		}
		for _, n := range sources {
			command += fmt.Sprintf(" --source %d", n)
		}
		e.say("redact_dry_run", fmt.Sprintf("%s --yes %s", command, rest[0]))
		return exitOK
	}
	e.say("redact_done")
	return e.sayCopiesNotRedacted(s)
}

// sayCopiesNotRedacted names the copies of the database kept from before
// upgrades, if there are any: a redaction does not reach them, so they may still
// hold the text. One can be as new as this very command, when it is the first
// to open the data folder after an upgrade. Fipni deletes none of them: each is
// a way back, and giving it up is the person's choice.
func (e env) sayCopiesNotRedacted(s *store.Store) int {
	copies, err := s.UpgradeCopies()
	if err != nil {
		return e.failed(err)
	}
	if len(copies) == 0 {
		return exitOK
	}
	e.say("redact_copies")
	for _, c := range copies {
		e.say("upgrade_copy", c.Name, e.when(c.Made))
	}
	e.say("redact_copies_help")
	return exitOK
}
