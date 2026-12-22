package core

import (
	"fmt"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// ErrStopped means the kill switch is on: every agent is refused until a
// person resumes Fipni.
var ErrStopped = i18n.Err("err_stopped")

// ErrPaused means this agent alone is stopped, by the runaway brake, until a
// person resumes it.
var ErrPaused = i18n.Err("err_paused")

// Stopped is the error for an agent that a switch keeps out.
type Stopped struct {
	Stop store.Stop
}

func (e *Stopped) Error() string {
	return fmt.Sprintf("%v (since %s, by %s)", e.Unwrap(), e.Stop.Since.Format(time.RFC3339), e.Stop.By)
}

func (e *Stopped) Unwrap() error {
	if e.Stop.Agent == "" {
		return ErrStopped
	}
	return ErrPaused
}

// brake is the runaway brake. It is asked just before every change: an agent
// that has already made as many changes as the person allows within the
// window is paused, alone, and this change is refused. Only a person resumes
// it. Two changes at the very same moment can both pass the last count, so it
// can let one or two more through: it is there to catch a runaway loop, not to
// count exactly.
//
// Refused requests have a count of their own, with the same numbers: see
// refused.
func (s *Service) brake(who string) error {
	return s.pauseAtLimit(who, "changes", s.store.RecentChanges)
}

// pauseAtLimit pauses an agent whose count has reached the person's limit, and
// returns the error that says so. what names the count in the log.
func (s *Service) pauseAtLimit(who, what string, count func(agent string, window time.Duration) (int, error)) error {
	settings := s.Settings()
	window, limit, err := settings.Brake()
	if err != nil {
		return err // the settings are checked before they are used, so this means a bug
	}
	if window == 0 {
		return nil
	}
	n, err := count(who, window)
	if err != nil {
		return err
	}
	if n < limit {
		return nil
	}
	stop, err := s.store.Pause(who, fmt.Sprintf("%d %s in %s", n, what, settings.BrakeWindow))
	if err != nil {
		return err
	}
	return &Stopped{stop}
}

// Stop pulls the kill switch, if the person lets agents do that
// (agents_may_stop). From then on every agent is refused, this one included.
// No agent can release it: only a person, with "fipni resume".
func (s *Service) Stop(who string) (store.Stop, error) {
	if err := known(who); err != nil {
		return store.Stop{}, err
	}
	if !s.Settings().AgentsMayStop {
		return store.Stop{}, s.refused(who, "stop", "",
			i18n.Err("err_agents_may_not_stop", ErrForbidden))
	}
	stop, _, err := s.store.Stop("", who)
	return stop, err
}
