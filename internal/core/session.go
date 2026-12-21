package core

import (
	"errors"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// The session start summary is what an agent asks for first: its rules, the
// current work, the to-dos waiting for it, what became of work it handed out,
// its approval requests, and what others changed since it last started. It is
// built from what Fipni saved, with no AI.

const (
	// SessionListMax is the most items in each list of the summary; each
	// list also says how many there are in all.
	SessionListMax = 20
	// FirstSessionLookback is how far back "what changed" looks the first
	// time an agent starts a session.
	FirstSessionLookback = 24 * time.Hour
	// TodoTextMax is the most characters of a to-do's note in the summary, and
	// of its reply. Every chat pays for the summary, and most to-dos in it are
	// not the one an agent goes on with; Todo gives the whole text.
	TodoTextMax = 300
)

// TodoList is part of the to-do list, with how many there are in all.
type TodoList struct {
	Todos []SessionTodo
	Total int
}

// SessionTodo is a to-do whose Note and Reply hold at most TodoTextMax
// characters each.
type SessionTodo struct {
	TodoView
	Cut bool // the to-do's note or reply is longer than shown
}

func shortTodo(v TodoView) SessionTodo {
	note, noteCut := fitWords(v.Note, TodoTextMax)
	reply, replyCut := fitWords(v.Reply, TodoTextMax)
	v.Note, v.Reply = note, reply
	return SessionTodo{v, noteCut || replyCut}
}

// Session is the summary an agent gets when it starts a session.
type Session struct {
	You    string
	Rights []string
	// LastSession is when it last started one (zero: never). Since is where
	// "what changed" starts: LastSession, or a day ago the first time.
	LastSession time.Time
	Since       time.Time
	Rules       []AgentRule
	// CanReadPages is false for a key without pages-read: the current work,
	// the to-dos and the changes are then left out.
	CanReadPages bool
	CurrentWork  Brief // the pages tagged TagCurrentWork, with their text
	// Shared is the folders a person shared with this agent: it may edit other
	// agents' pages there without waiting. It is empty for a key without
	// pages-write, to which sharing gives nothing.
	Shared       []string
	Inbox        TodoList // unfinished to-dos for this agent, or taken by it
	ForAnyone    TodoList // open to-dos for any agent that nobody has taken
	News         TodoList // to-dos it made that someone else changed since
	Approvals    []store.Approval
	Changes      []store.Entry // what others changed since, newest first
	ChangesTotal int
	// Decisions and Mistakes are pages tagged TagDecision or TagMistake that
	// anyone made or changed since, newest first: what was decided, and what
	// to avoid, before the agent starts work.
	Decisions PageList
	Mistakes  PageList
}

// The tags that mark decision and mistake pages, as the built-in templates
// give them.
const (
	TagDecision = "decision"
	TagMistake  = "mistake"
)

// PageList is up to SessionListMax pages, and how many there are in all.
type PageList struct {
	Pages []store.Record
	Total int
	// Replaced says which of the pages no longer hold, by page ID.
	Replaced map[string]*Replaced
}

// StartSession builds an agent's summary, and records that it started now,
// so the next summary starts from here.
func (s *Service) StartSession(who, lang string) (Session, error) {
	if err := known(who); err != nil {
		return Session{}, err
	}
	p, err := AgentPrincipal(s.store.Access, who)
	if errors.Is(err, store.ErrNoSuchAgent) {
		return Session{}, i18n.Err("err_no_key", ErrForbidden, who)
	}
	if err != nil {
		return Session{}, err
	}
	out := Session{You: who, Rights: p.Rights, CanReadPages: p.Has(RightPagesRead)}
	if out.Rules, err = RulesFor(s.store.Access, who, lang); err != nil {
		return Session{}, err
	}
	if p.Has(RightPagesWrite) {
		if out.Shared, err = s.foldersSharedWith(who); err != nil {
			return Session{}, err
		}
	}
	if out.Approvals, err = s.store.AgentApprovals(who, SessionListMax); err != nil {
		return Session{}, err
	}
	if out.LastSession, err = s.store.StartSession(who); err != nil {
		return Session{}, err
	}
	out.Since = out.LastSession
	if out.Since.IsZero() {
		out.Since = s.store.Now().Add(-FirstSessionLookback).UTC() // in UTC, as every other time Fipni gives
	}
	if !out.CanReadPages {
		return out, nil
	}
	if out.CurrentWork, err = s.currentWork(); err != nil {
		return Session{}, err
	}
	lists := []struct {
		into *TodoList
		q    store.TodoQuery
	}{
		{&out.Inbox, store.TodoQuery{ForOrTakenBy: who, State: store.TodoOpen}},
		{&out.ForAnyone, store.TodoQuery{ForAnyone: true, State: store.TodosUntaken}},
		{&out.News, store.TodoQuery{CreatedBy: who, ChangedSince: out.Since, NotChangedBy: who}},
	}
	for _, l := range lists {
		l.q.Limit = SessionListMax
		list, total, err := s.store.Todos(l.q)
		if err != nil {
			return Session{}, err
		}
		l.into.Total, l.into.Todos = total, []SessionTodo{}
		for _, t := range list {
			v, err := s.todoView(t)
			if err != nil {
				return Session{}, err
			}
			l.into.Todos = append(l.into.Todos, shortTodo(v))
		}
	}
	out.Changes, out.ChangesTotal, err = s.store.OthersChanges(who, out.Since, SessionListMax)
	if err != nil {
		return Session{}, err
	}
	for _, l := range []struct {
		into *PageList
		tag  string
	}{{&out.Decisions, TagDecision}, {&out.Mistakes, TagMistake}} {
		pages, total, err := s.store.TaggedSince(l.tag, out.Since, SessionListMax)
		if err != nil {
			return Session{}, err
		}
		*l.into = PageList{append([]store.Record{}, pages...), total, s.replacedAmong(pages)}
	}
	return out, nil
}
