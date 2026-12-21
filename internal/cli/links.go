package cli

import (
	"fmt"

	"github.com/fipni-app/fipni/internal/core"
)

// links is "fipni links PATH": which pages a page links to, which link to it,
// and its old paths. It only reads, and opens only the database, so it works
// while the server runs. Paths are always valid page paths; titles, which an
// agent wrote, are not printed.
func (e env) links(args []string) int {
	dir, rest, ok := e.parse("links", args, 1)
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	got, err := core.LinksOf(a, rest[0])
	if err != nil {
		return e.failed(err)
	}
	switch {
	case got.Found:
		e.say("links_page", got.Path)
	case got.MovedTo != "":
		e.say("links_moved", got.Path, got.MovedTo)
	default:
		e.say("links_no_page", got.Path)
	}
	if got.Found {
		fmt.Fprintln(e.stdout)
		e.say("links_to", len(got.Out))
		for _, l := range got.Out {
			switch {
			case l.MovedTo != "":
				e.say("links_line_moved", l.Path, l.MovedTo)
			case !l.Found:
				e.say("links_line_broken", l.Path)
			default:
				e.say("links_line", l.Path)
			}
		}
	}
	fmt.Fprintln(e.stdout)
	e.say("links_from", got.InTotal)
	for _, r := range got.In {
		e.say("links_line", r.Path)
	}
	if len(got.In) < got.InTotal {
		e.say("links_more", got.InTotal-len(got.In))
	}
	if len(got.OldPaths) > 0 {
		fmt.Fprintln(e.stdout)
		e.say("links_old", len(got.OldPaths))
		for _, p := range got.OldPaths {
			e.say("links_line", p)
		}
	}
	return exitOK
}
