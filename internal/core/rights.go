package core

import (
	"errors"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// What an agent's key may do. A key holds a set of these, chosen when the
// agent is invited.
const (
	RightPagesRead    = "pages-read"    // search, browse and read pages, their history, the trash and the log; see to-dos
	RightPagesWrite   = "pages-write"   // make, change, trash and restore pages; add and change to-dos
	RightSecretNames  = "secret-names"  // see which secrets exist, never their values
	RightSecretCreate = "secret-create" // store a new secret
	RightSecretRead   = "secret-read"   // read the value of a secret it made or was granted
)

// AllRights is every right, in a fixed order. A person holds all of them, and
// so does a key invited without --rights.
var AllRights = []string{RightPagesRead, RightPagesWrite, RightSecretNames, RightSecretCreate, RightSecretRead}

// needs lists the rights each right depends on: changing a page means reading
// it first, and doing anything with secrets means seeing their names.
var needs = map[string]string{
	RightPagesWrite:   RightPagesRead,
	RightSecretCreate: RightSecretNames,
	RightSecretRead:   RightSecretNames,
}

// ParseRights reads a list such as "pages-read,secret-names", or "all". The
// result is in AllRights order, without repeats.
func ParseRights(text string) ([]string, error) {
	if strings.TrimSpace(text) == "all" {
		return slices.Clone(AllRights), nil
	}
	asked := map[string]bool{}
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if !slices.Contains(AllRights, part) {
			return nil, invalid("err_unknown_right", part, strings.Join(AllRights, ", "))
		}
		asked[part] = true
	}
	var out []string
	for _, r := range AllRights {
		if !asked[r] {
			continue
		}
		if need, ok := needs[r]; ok && !asked[need] {
			return nil, invalid("err_right_needs", r, need)
		}
		out = append(out, r)
	}
	return out, nil
}

// Principal is whoever asks for something: a person at the fipni command, or an
// agent with its key's rights.
type Principal struct {
	Name   string
	Rights []string
}

// PersonPrincipal is the person typing fipni commands. They hold every right.
func PersonPrincipal() Principal {
	return Principal{Name: store.Person, Rights: slices.Clone(AllRights)}
}

// AgentPrincipal is an agent that still has access, with its key's rights.
func AgentPrincipal(a *store.Access, name string) (Principal, error) {
	stored, err := a.AgentRights(name)
	if err != nil {
		return Principal{}, err
	}
	rights, err := ParseRights(stored)
	if err != nil {
		// Never act on rights that cannot be read: treat them as none.
		return Principal{}, i18n.Err("err_rights_unreadable", name, err)
	}
	return Principal{Name: name, Rights: rights}, nil
}

// Has reports whether p holds a right.
func (p Principal) Has(right string) bool { return slices.Contains(p.Rights, right) }

// within reports whether every one of asked is also held by p.
func (p Principal) within(asked []string) bool {
	for _, r := range asked {
		if !p.Has(r) {
			return false
		}
	}
	return true
}

// ErrNoRight means the caller's key does not hold the right it needs.
var ErrNoRight = i18n.Err("err_no_right")

// allow checks that an agent's key holds a right. Every method an agent can
// reach calls it, here in core, so REST and MCP cannot differ. An agent whose
// rights cannot be found or read gets none.
func (s *Service) allow(who, right string) error {
	if err := known(who); err != nil {
		return err
	}
	p, err := AgentPrincipal(s.store.Access, who)
	if errors.Is(err, store.ErrNoSuchAgent) {
		return i18n.Err("err_no_key", ErrForbidden, who)
	}
	if err != nil {
		return err
	}
	if !p.Has(right) {
		return i18n.Err("err_pair", ErrNoRight, right)
	}
	return nil
}
