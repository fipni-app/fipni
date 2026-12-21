package core

import (
	"errors"
	"slices"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// A person can give an agent automatic access to new secrets, with
// "fipni secrets auto-grant". Every secret made from then on, by any agent, is
// locked to it as well, in the same step that saves the secret. Nothing is
// unlocked for that: the value is at hand only while its creator hands it over.
// Secrets that exist already are not touched, and one secret can still be
// taken back with "fipni secrets ungrant". No REST address or MCP tool reaches
// the functions that start or stop this.

// AutoGrant gives an agent automatic access to new secrets. The agent needs a
// key with the secret-read right. It returns whether that changed anything,
// and the names of the secrets the agent still cannot read.
func AutoGrant(a *store.Access, agent string) (changed bool, closed []string, err error) {
	p, err := AgentPrincipal(a, agent)
	if errors.Is(err, store.ErrNoSuchAgent) {
		return false, nil, invalid("err_no_agent_with_key", agent)
	}
	if err != nil {
		return false, nil, err
	}
	if !p.Has(RightSecretRead) {
		return false, nil, invalid("err_auto_reader_no_right", agent)
	}
	if changed, err = a.AddAutoReader(agent); err != nil {
		return false, nil, err
	}
	// Looked up only now, so a secret made a moment ago is in one or the other.
	closed, err = secretNames(a, func(s store.Secret) bool { return !canRead(agent, s) })
	return changed, closed, err
}

// AutoUngrant ends an agent's automatic access to new secrets. It returns the
// names of the secrets other agents made that it can still read: those stay
// as they are until a person takes them back one by one.
func AutoUngrant(a *store.Access, agent string) (open []string, err error) {
	if err := a.RemoveAutoReader(agent); err != nil {
		return nil, i18n.Err("err_pair", agent, err)
	}
	return secretNames(a, func(s store.Secret) bool { return slices.Contains(s.Readers, agent) })
}

func secretNames(a *store.Access, which func(store.Secret) bool) ([]string, error) {
	all, err := a.Secrets()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range all {
		if which(s) {
			out = append(out, s.Name)
		}
	}
	return out, nil
}

// ReadsNewSecrets reports whether new secrets are locked to an agent on the
// list now. It needs the same as for "fipni secrets grant": a key, with the
// secret-read right. Rights that cannot be read count as none.
func ReadsNewSecrets(r store.AutoReader) bool {
	rights, err := ParseRights(r.Rights)
	return err == nil && r.HasKey && slices.Contains(rights, RightSecretRead)
}

// newSecretReaders chooses the agents with automatic access to a new secret,
// besides its creator, who reads it anyway. seen is the whole list they were
// chosen from, which the store compares again as it saves.
func newSecretReaders(a *store.Access, creator string) (readers []string, seen []store.AutoReader, err error) {
	seen, err = a.AutoReaders()
	if err != nil {
		return nil, nil, err
	}
	for _, r := range seen {
		if r.Agent != creator && ReadsNewSecrets(r) {
			readers = append(readers, r.Agent)
		}
	}
	return readers, seen, nil
}
