package cli

import (
	"fmt"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/web"
)

// web is "fipni web": a one-time link to the person's read-only web page. Only
// someone who can open Fipni's data can make one, so run it as the user Fipni
// runs as. It works only while the server runs: with none running, another
// program could be answering at Fipni's address.
func (e env) web(args []string) int {
	dir, _, ok := e.parse("web", args, 0)
	if !ok {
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
	// Only a running Fipni can take the link. While none runs, another program
	// could be listening at its address, and would receive the code.
	if running, err := store.Running(dir); err != nil {
		return e.failed(err)
	} else if !running {
		fmt.Fprintln(e.stderr, e.text.T("web_not_running", settings.Listen))
		return exitFailed
	}
	login, expires, err := core.NewWebLink(a, time.Now())
	if err != nil {
		return e.failed(err)
	}
	// Like an invite code, the link is a secret Fipni shows once: the person
	// has to open it. It works once and expires.
	e.say("web_link_made", e.when(expires))
	fmt.Fprintf(e.stdout, "\n    http://%s%s?code=%s\n\n", settings.Listen, web.LoginPath, login)
	if settings.NetworkListen != "" {
		e.say("web_link_network")
		fmt.Fprintf(e.stdout, "\n    https://%s%s?code=%s\n\n", settings.NetworkListen, web.LoginPath, login)
	}
	e.say("web_link_next")
	return exitOK
}
