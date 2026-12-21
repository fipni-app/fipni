package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// transferRequest is what "fipni transfer-owner --yes" sends to a running
// server.
type transferRequest struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Folder string `json:"folder,omitempty"` // "": every page
}

// answerTransfer is how the running server answers a transfer request.
func answerTransfer(service *core.Service) func([]byte) ([]byte, error) {
	return func(data []byte) ([]byte, error) {
		var r transferRequest
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		for _, name := range []string{r.From, r.To} {
			if !store.ValidAgentName(name) {
				return nil, i18n.Err("err_not_agent_name", name)
			}
		}
		done, err := service.TransferOwner(r.From, r.To, r.Folder)
		if err != nil {
			return nil, err
		}
		return json.Marshal(done)
	}
}

// transferOwner is "fipni transfer-owner --from OLD --to NEW [--folder FOLDER]
// [--yes]". Without --yes it only shows what it would do.
func (e env) transferOwner(ctx context.Context, args []string) int {
	var r transferRequest
	var folder typed
	var yes bool
	dir, _, ok := e.parse("transfer-owner", args, 0, func(f *flag.FlagSet) {
		f.StringVar(&r.From, "from", "", "")
		f.StringVar(&r.To, "to", "", "")
		f.Var(&folder, "folder", "")
		f.BoolVar(&yes, "yes", false, "")
	})
	if !ok {
		return exitUsage
	}
	r.Folder = strings.TrimSuffix(folder.text, "/")
	// A folder that was given but is empty, such as "$FOLDER" in a script that
	// never set it, must not mean every page.
	if !store.ValidAgentName(r.From) || !store.ValidAgentName(r.To) || (folder.given && r.Folder == "") {
		fmt.Fprintln(e.stderr, e.text.T("transfer_usage"))
		return exitUsage
	}

	if !yes {
		a, code := e.access(dir)
		if a == nil {
			return code
		}
		defer a.Close()
		plan, err := core.PlanTransfer(a, r.From, r.To, r.Folder)
		if err != nil {
			return e.failed(err)
		}
		e.showTransfer(r, plan, false)
		if len(plan.Steps) > 0 {
			command := "fipni transfer-owner --from " + r.From + " --to " + r.To
			if r.Folder != "" {
				command += " --folder " + r.Folder
			}
			e.say("transfer_dry", command+" --yes")
		}
		return exitOK
	}

	// Carry it out: here if no server runs, otherwise through the server,
	// which is the only one allowed to change pages while it runs.
	var done core.Transfer
	s, err := openExisting(dir)
	switch {
	case errors.Is(err, store.ErrInUse):
		data, _ := json.Marshal(r)
		var answer []byte
		if answer, err = backup.Ask(ctx, dir, "transfer-owner", data, 15*time.Second); err == nil {
			err = json.Unmarshal(answer, &done)
		}
	case err == nil:
		defer s.Close()
		if err := e.sayUpgradeCopies(s, false); err != nil {
			return e.failed(err)
		}
		var settings config.Config
		if settings, err = config.Load(dir); err == nil {
			done, err = core.New(s, settings).TransferOwner(r.From, r.To, r.Folder)
		}
	}
	if errors.Is(err, backup.ErrNoAnswer) {
		fmt.Fprintln(e.stderr, e.text.T("transfer_no_answer"))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	e.showTransfer(r, done, true)
	for _, step := range done.Steps {
		if step.Error != "" {
			e.say("transfer_again")
			return exitFailed
		}
	}
	return exitOK
}

// showTransfer lists, page by page, what a transfer would do or did. Paths are
// always valid page paths.
func (e env) showTransfer(r transferRequest, t core.Transfer, done bool) {
	where := e.text.T("transfer_everywhere")
	if r.Folder != "" {
		where = e.text.T("transfer_in_folder", r.Folder+"/")
	}
	switch {
	case len(t.Steps) == 0:
		e.say("transfer_none", r.From, where)
	case done:
		e.say("transfer_did", r.From, r.To, where, len(t.Steps))
	default:
		e.say("transfer_would", r.From, r.To, where, len(t.Steps))
	}
	for _, step := range t.Steps {
		var parts []string
		switch {
		case step.Error != "":
			why := step.Error // as saved, should the error itself be gone
			if step.Err != nil {
				why = e.text.Error(step.Err)
			}
			parts = append(parts, e.text.T("transfer_failed", why))
		case step.Done:
			parts = append(parts, e.text.T("transfer_done"))
		}
		if step.ClearBackup && step.Error == "" {
			parts = append(parts, e.text.T("transfer_backup_cleared", r.To))
		}
		line := fmt.Sprintf("  %-30q %s", step.Path, strings.Join(parts, "; "))
		fmt.Fprintln(e.stdout, strings.TrimRight(line, " "))
	}
	if t.BackupOnly > 0 {
		e.say("transfer_backup_only", r.From, t.BackupOnly)
	}
	if len(t.Steps) > 0 {
		e.say("transfer_untouched")
	}
}
