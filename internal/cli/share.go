package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// share is "fipni share [on FOLDER AGENT | off FOLDER AGENT]": the folders in
// which the person lets an agent edit other agents' pages without asking. It
// opens only the database, so it works while the server runs, and takes effect
// with the agent's next change.
func (e env) share(args []string) int {
	dir, words, ok := e.parse("share", args, -1)
	if !ok {
		return exitUsage
	}
	word := ""
	if len(words) > 0 {
		word = words[0]
	}
	wanted, known := map[string]int{"": 0, "on": 3, "off": 3}[word]
	if !known || len(words) != wanted {
		fmt.Fprintln(e.stderr, e.text.T("share_usage"))
		return exitUsage
	}
	var settings config.Config
	if word != "off" { // taking it back works whatever state config.json is in
		var err error
		if settings, err = config.Load(dir); err != nil {
			return e.failed(err)
		}
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	switch word {
	case "on":
		folder, changed, pages, err := core.ShareFolder(a, words[1], words[2])
		if err != nil {
			return e.failed(err)
		}
		if !changed {
			e.say("share_already", folder+"/", words[2])
		} else {
			e.say("share_on", folder+"/", words[2], pages)
			if pages == 0 {
				e.say("share_empty")
			}
			e.say("share_undo", folder, words[2])
		}
		if err := e.shareIdle(a, words[2]); err != nil {
			return e.failed(err)
		}
		e.shareSettings(settings)
	case "off":
		folder, err := core.UnshareFolder(a, words[1], words[2])
		if err != nil {
			return e.failed(err)
		}
		e.say("share_off", folder+"/", words[2])
		return e.stillShared(a, folder, words[2])
	default:
		return e.listShared(a, settings)
	}
	return exitOK
}

func (e env) listShared(a *store.Access, settings config.Config) int {
	all, err := a.SharedFolders()
	if err != nil {
		return e.failed(err)
	}
	if len(all) == 0 {
		e.say("share_none")
		return exitOK
	}
	e.say("share_header")
	var everyone []string
	for i := 0; i < len(all); {
		folder, agents := all[i].Folder, []string{}
		for ; i < len(all) && all[i].Folder == folder; i++ {
			agents = append(agents, all[i].Agent)
		}
		e.say("share_line", folder+"/", strings.Join(agents, ", "))
		everyone = append(everyone, agents...)
	}
	slices.Sort(everyone)
	if err := e.shareIdle(a, slices.Compact(everyone)...); err != nil {
		return e.failed(err)
	}
	e.shareSettings(settings)
	return exitOK
}

// shareIdle says which of these agents edit nothing in a shared folder now,
// and why: no key, as after a restore, or a key that may not write pages.
func (e env) shareIdle(a *store.Access, agents ...string) error {
	for _, agent := range agents {
		hasKey, may, err := core.WritesPages(a, agent)
		switch {
		case err != nil:
			return err
		case !hasKey:
			e.say("share_no_key", agent)
		case !may:
			e.say("share_no_right", agent)
		}
	}
	return nil
}

// stillShared tells the person when the agent may still edit in the folder
// they just took back, because a folder above it or inside it is shared with
// the agent too: "off" never seems to do more than it did.
func (e env) stillShared(a *store.Access, folder, agent string) int {
	all, err := a.SharedFolders()
	if err != nil {
		return e.failed(err)
	}
	for _, f := range all {
		if f.Agent == agent && (strings.HasPrefix(folder, f.Folder+"/") || strings.HasPrefix(f.Folder, folder+"/")) {
			e.say("share_still", f.Folder+"/", agent)
		}
	}
	return exitOK
}

// shareSettings says when sharing makes no difference, because the person's
// setting makes every change wait, or none.
func (e env) shareSettings(settings config.Config) {
	if settings.ApprovalFor != config.ApprovalOthersPages {
		e.say("share_" + settings.ApprovalFor)
	}
}
