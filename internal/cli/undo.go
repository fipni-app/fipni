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

// undoRequest is what "fipni undo --yes" sends to a running server.
type undoRequest struct {
	Agent string    `json:"agent"`
	Since time.Time `json:"since"`
}

// answerUndo is how the running server answers an undo request.
func answerUndo(service *core.Service) func([]byte) ([]byte, error) {
	return func(data []byte) ([]byte, error) {
		var r undoRequest
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		if !store.ValidAgentName(r.Agent) {
			return nil, i18n.Err("err_not_agent_name", r.Agent)
		}
		steps, err := service.Undo(r.Agent, r.Since)
		if err != nil {
			return nil, err
		}
		return json.Marshal(steps)
	}
}

// sinceLayout is how undo shows its starting time, in its headings and in the
// command it suggests: to the second, with the offset from UTC, so the
// suggested command names exactly the time the plan was made for (even in the
// hour that repeats when the clocks go back). parseSince reads it.
const sinceLayout = "2006-01-02 15:04:05 -07:00"

// parseSince reads "2h" (that long ago), or a date and time on this computer's
// clock such as "2026-12-01 14:30", or just a date. The result is cut to whole
// seconds, so that it can be printed exactly with sinceLayout.
func parseSince(text string, now time.Time) (time.Time, error) {
	if d, err := time.ParseDuration(text); err == nil && d > 0 {
		return now.Add(-d).Truncate(time.Second), nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05", sinceLayout, "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return t.Truncate(time.Second), nil
		}
	}
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t.Truncate(time.Second), nil
	}
	return time.Time{}, i18n.Err("err_not_a_time")
}

// exactly shows an undo's starting time as sinceLayout, on this computer's clock.
func exactly(t time.Time) string { return t.Local().Format(sinceLayout) }

// undo is "fipni undo --since WHEN [--yes] NAME". Without --yes it only shows
// what it would do.
func (e env) undo(ctx context.Context, args []string) int {
	var sinceText string
	var yes bool
	dir, rest, ok := e.parse("undo", args, 1, func(f *flag.FlagSet) {
		f.StringVar(&sinceText, "since", "", "")
		f.BoolVar(&yes, "yes", false, "")
	})
	if !ok {
		return exitUsage
	}
	agent := rest[0]
	since, err := parseSince(sinceText, time.Now())
	if err != nil || !store.ValidAgentName(agent) {
		fmt.Fprintln(e.stderr, e.text.T("undo_usage"))
		return exitUsage
	}

	if !yes {
		a, code := e.access(dir)
		if a == nil {
			return code
		}
		defer a.Close()
		steps, err := core.PlanUndo(a, agent, since)
		if err != nil {
			return e.failed(err)
		}
		e.showUndo(agent, since, steps, false)
		if len(steps) > 0 {
			e.say("undo_dry", exactly(since), agent)
		}
		return exitOK
	}

	// Carry it out: here if no server runs, otherwise through the server,
	// which is the only one allowed to change pages while it runs.
	var steps []core.UndoStep
	s, err := openExisting(dir)
	switch {
	case errors.Is(err, store.ErrInUse):
		data, _ := json.Marshal(undoRequest{agent, since})
		var answer []byte
		if answer, err = backup.Ask(ctx, dir, "undo", data, 15*time.Second); err == nil {
			err = json.Unmarshal(answer, &steps)
		}
	case err == nil:
		defer s.Close()
		var settings config.Config
		if settings, err = config.Load(dir); err == nil {
			steps, err = core.New(s, settings).Undo(agent, since)
		}
	}
	if errors.Is(err, backup.ErrNoAnswer) {
		fmt.Fprintln(e.stderr, e.text.T("undo_no_answer"))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	e.showUndo(agent, since, steps, true)
	for _, step := range steps {
		if step.Error != "" {
			return exitFailed
		}
	}
	return exitOK
}

// showUndo lists, page by page, what undo would do or did.
func (e env) showUndo(agent string, since time.Time, steps []core.UndoStep, done bool) {
	if len(steps) == 0 {
		e.say("undo_none", agent, exactly(since))
		return
	}
	if done {
		e.say("undo_did", agent, exactly(since))
	} else {
		e.say("undo_would", agent, exactly(since))
	}
	skipped := false
	for _, step := range steps {
		var what string
		switch step.Skip {
		case core.SkipOthers:
			what = e.text.T("undo_skip_others", strings.Join(step.Others, ", "))
		case core.SkipChanged:
			what = e.text.T("undo_skip_changed", agent)
		case core.SkipPathTaken:
			what = e.text.T("undo_skip_path")
		case core.SkipNothing:
			what = e.text.T("undo_skip_nothing")
		default:
			var parts []string
			if step.Restore {
				parts = append(parts, e.text.T("undo_restore"))
			}
			if step.RevertTo > 0 {
				parts = append(parts, e.text.T("undo_revert", step.RevertTo))
			}
			if step.MoveTo != "" {
				parts = append(parts, e.text.T("undo_move", step.MoveTo))
			}
			if step.Trash {
				parts = append(parts, e.text.T("undo_trash"))
			}
			what = strings.Join(parts, e.text.T("undo_then"))
			switch {
			case step.Error != "":
				why := step.Error // as saved, should the error itself be gone
				if step.Err != nil {
					why = e.text.Error(step.Err)
				}
				what = e.text.T("undo_failed", what, why)
			case step.Done:
				what = e.text.T("undo_done", what)
			}
		}
		if step.Skip != "" && step.Skip != core.SkipNothing {
			skipped = true
		}
		fmt.Fprintf(e.stdout, "  %-30q %s\n", step.Path, what)
	}
	if skipped {
		e.say("undo_skipped_help")
	}
}
