package cli

import (
	"errors"
	"flag"

	"github.com/fipni-app/fipni/internal/store"
)

// stop is "fipni stop": the kill switch. Every agent is refused at once.
func (e env) stop(args []string) int {
	dir, _, ok := e.parse("stop", args, 0)
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	stop, pulled, err := a.Stop("", store.Person)
	if err != nil {
		return e.failed(err)
	}
	if pulled {
		e.say("stop_done")
	} else {
		e.say("stop_already", e.when(stop.Since), stop.By)
	}
	return exitOK
}

// resume is "fipni resume" (the kill switch) and "fipni resume --agent NAME"
// (an agent the runaway brake paused). Only a person can do this: there is no
// REST or MCP way.
func (e env) resume(args []string) int {
	var agent string
	dir, _, ok := e.parse("resume", args, 0, func(f *flag.FlagSet) {
		f.StringVar(&agent, "agent", "", "")
	})
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	err := a.Resume(agent)
	switch {
	case errors.Is(err, store.ErrNotStopped) && agent == "":
		e.say("resume_not_stopped")
	case errors.Is(err, store.ErrNotStopped):
		e.say("resume_not_paused", agent)
	case err != nil:
		return e.failed(err)
	case agent == "":
		e.say("resumed")
	default:
		e.say("resumed_agent", agent)
	}
	return exitOK
}
