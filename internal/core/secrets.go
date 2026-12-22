package core

import (
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

// How secrets work, in short:
//   - Each value is locked (internal/secrets, with age) to its creator, the
//     agents a person allowed to read it (that one secret, or every new one:
//     autogrant.go), and the person's recovery key.
//   - Each agent's identity is made by Fipni and kept in the database, locked
//     to the unlock key, a file in the data folder that is never backed up.
//   - Reading checks the rule here first, then unlocks with only the asking
//     agent's identity. So the rule holds twice: a mistake in the check
//     still cannot unlock a value that was never locked to that agent.

// Errors about secrets as a whole.
var (
	ErrSecretsNotSetUp = i18n.Err("err_secrets_not_set_up")
	ErrSecretsLocked   = i18n.Err("err_secrets_locked")
)

var secretName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// ValidSecretName checks a secret's name. Names look like environment
// variables, such as GITHUB_TOKEN, because fipni run hands a value to a program
// under its name.
func ValidSecretName(name string) error {
	if !secretName.MatchString(name) {
		return invalid("err_secret_name")
	}
	return nil
}

func checkSecretValue(value string) error {
	switch {
	case value == "":
		return invalid("err_value_empty")
	case len(value) > secrets.MaxValueBytes:
		return invalid("err_value_size")
	case !utf8.ValidString(value) || strings.ContainsRune(value, 0):
		return invalid("err_value_text")
	}
	return nil
}

// unlockKey holds how core gets the unlock key. The key is a file, and core
// never touches files itself: the fipni command that starts the server says
// how to read it.
type unlockKey struct {
	mu     sync.Mutex
	load   func() (string, error)
	cached string
}

// UseUnlockKey tells core how to read the unlock key. It is read when first
// needed and kept only once it matches what the database expects; when the
// kept one stops matching ("fipni secrets init" or "recover" made a new one),
// the file is read again. So neither needs a restart.
func (s *Service) UseUnlockKey(load func() (string, error)) {
	s.unlock.mu.Lock()
	defer s.unlock.mu.Unlock()
	s.unlock.load, s.unlock.cached = load, ""
}

// keys is what core needs to lock and unlock.
type keys struct {
	unlock            string // the unlock identity
	unlockRecipient   string
	recoveryRecipient string
}

// ready returns the keys, or says why secrets cannot be used yet.
func (s *Service) ready() (keys, error) {
	k, err := readyKeys(s.store.Access, s.unlockIdentity)
	if errors.Is(err, ErrSecretsLocked) && s.forgetUnlockKey() {
		// The kept key no longer matches: read the file again.
		k, err = readyKeys(s.store.Access, s.unlockIdentity)
	}
	if err == nil {
		s.keepUnlockKey(k.unlock)
	}
	return k, err
}

// unlockIdentity returns the kept unlock key, or reads the file.
func (s *Service) unlockIdentity() (string, error) {
	s.unlock.mu.Lock()
	defer s.unlock.mu.Unlock()
	if s.unlock.cached != "" {
		return s.unlock.cached, nil
	}
	if s.unlock.load == nil {
		return "", fs.ErrNotExist
	}
	return s.unlock.load()
}

// keepUnlockKey keeps a key that matched, so the file is not read each time.
func (s *Service) keepUnlockKey(identity string) {
	s.unlock.mu.Lock()
	defer s.unlock.mu.Unlock()
	s.unlock.cached = identity
}

// forgetUnlockKey drops the kept key, and says whether there was one.
func (s *Service) forgetUnlockKey() bool {
	s.unlock.mu.Lock()
	defer s.unlock.mu.Unlock()
	had := s.unlock.cached != ""
	s.unlock.cached = ""
	return had
}

// readyKeys checks that secrets are set up and that the unlock key matches
// what the database expects. A person's commands use it too.
func readyKeys(a *store.Access, load func() (string, error)) (keys, error) {
	var k keys
	var err error
	k.unlockRecipient, k.recoveryRecipient, err = a.SecretsSetup()
	if err != nil {
		return k, err
	}
	if k.unlockRecipient == "" || k.recoveryRecipient == "" {
		return k, ErrSecretsNotSetUp
	}
	k.unlock, err = load()
	if errors.Is(err, fs.ErrNotExist) {
		return k, ErrSecretsLocked
	}
	if err != nil {
		return k, err
	}
	if got, err := secrets.RecipientOf(k.unlock); err != nil || got != k.unlockRecipient {
		return k, ErrSecretsLocked
	}
	return k, nil
}

// identityFor returns an agent's recipient, making the agent an identity if
// it has none yet.
func identityFor(a *store.Access, k keys, agent string) (string, error) {
	id, found, err := a.AgentIdentity(agent)
	if err != nil || found {
		return id.Recipient, err
	}
	identity, recipient, err := secrets.NewIdentity()
	if err != nil {
		return "", err
	}
	locked, err := secrets.Lock([]byte(identity), k.unlockRecipient)
	if err != nil {
		return "", err
	}
	stored, err := a.AddAgentIdentity(store.AgentIdentity{Agent: agent, Recipient: recipient, Locked: locked})
	return stored.Recipient, err
}

// agentIdentity unlocks an agent's identity.
func agentIdentity(a *store.Access, k keys, agent string) (string, error) {
	id, found, err := a.AgentIdentity(agent)
	if err != nil {
		return "", err
	}
	if !found {
		// Fipni makes an identity before locking anything to an agent, so
		// nothing can be locked to one that has none.
		return "", i18n.Err("err_nothing_locked_to", ErrForbidden, agent)
	}
	identity, err := secrets.Unlock(id.Locked, k.unlock)
	if errors.Is(err, secrets.ErrCannotUnlock) {
		return "", i18n.Err("err_identity_other_key", ErrSecretsLocked, agent)
	}
	return string(identity), err
}

// recipientsOf lists who a secret's value is locked to: its creator, its
// readers and the recovery key.
func recipientsOf(a *store.Access, k keys, creator string, readers []string) ([]string, error) {
	var out []string
	for _, agent := range append([]string{creator}, readers...) {
		r, err := identityFor(a, k, agent)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return append(out, k.recoveryRecipient), nil
}

// SecretInfo is what an agent may know about a secret: never its value.
type SecretInfo struct {
	Name    string
	Creator string
	Version int
	Created time.Time
	Updated time.Time
	CanRead bool // whether the asking agent may read its value
}

func canRead(who string, s store.Secret) bool {
	return who == s.Creator || slices.Contains(s.Readers, who)
}

func (s *Service) info(who string, sec store.Secret) (SecretInfo, error) {
	p, err := AgentPrincipal(s.store.Access, who)
	if err != nil {
		return SecretInfo{}, err
	}
	return SecretInfo{Name: sec.Name, Creator: sec.Creator, Version: sec.Version, Created: sec.Created, Updated: sec.Updated,
		CanRead: p.Has(RightSecretRead) && canRead(who, sec)}, nil
}

// ListSecrets lists secrets by name. No value is ever listed.
func (s *Service) ListSecrets(who string) ([]SecretInfo, error) {
	if err := s.allow(who, RightSecretNames); err != nil {
		return nil, err
	}
	all, err := s.store.Secrets()
	if err != nil {
		return nil, err
	}
	out := []SecretInfo{}
	for _, sec := range all {
		info, err := s.info(who, sec)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

// CreateSecret stores a new secret. Its value is locked at once, to the
// creator, the agents a person gave automatic access to new secrets, and the
// recovery key; it is never stored or logged unlocked.
func (s *Service) CreateSecret(who, name, value string) (SecretInfo, error) {
	info, err := s.createSecret(who, name, value)
	if err != nil {
		return info, s.refused(who, "create_secret", name, err)
	}
	return info, nil
}

func (s *Service) createSecret(who, name, value string) (SecretInfo, error) {
	if err := s.allow(who, RightSecretCreate); err != nil {
		return SecretInfo{}, err
	}
	if err := errors.Join(ValidSecretName(name), checkSecretValue(value)); err != nil {
		return SecretInfo{}, err
	}
	k, err := s.ready()
	if err != nil {
		return SecretInfo{}, err
	}
	if _, err := s.store.Secret(name); err == nil {
		return SecretInfo{}, store.ErrSecretExists
	} else if !errors.Is(err, store.ErrNoSuchSecret) {
		return SecretInfo{}, err
	}
	if err := s.brake(who); err != nil {
		return SecretInfo{}, err
	}
	readers, seen, err := newSecretReaders(s.store.Access, who)
	if err != nil {
		return SecretInfo{}, err
	}
	to, err := recipientsOf(s.store.Access, k, who, readers)
	if err != nil {
		return SecretInfo{}, err
	}
	locked, err := secrets.Lock([]byte(value), to...)
	if err != nil {
		return SecretInfo{}, err
	}
	sec, err := s.store.AddSecret(name, who, locked, readers, seen)
	if err != nil {
		return SecretInfo{}, err
	}
	return s.info(who, sec)
}

// ReadSecret returns a secret's value, to its creator or an agent a person
// allowed to read it, if that agent's key has the secret-read right. Every
// read is logged, by name.
func (s *Service) ReadSecret(who, name string) (string, error) {
	value, err := s.readSecret(who, name)
	if err != nil {
		return "", s.refused(who, "read_secret", name, err)
	}
	return value, nil
}

func (s *Service) readSecret(who, name string) (string, error) {
	if err := s.allow(who, RightSecretRead); err != nil {
		return "", err
	}
	sec, err := s.store.Secret(name)
	if err != nil {
		return "", err
	}
	if !canRead(who, sec) {
		return "", i18n.Err("err_secret_read_who", ErrForbidden, name)
	}
	k, err := s.ready()
	if err != nil {
		return "", err
	}
	identity, err := agentIdentity(s.store.Access, k, who)
	if err != nil {
		return "", err
	}
	value, err := secrets.Unlock(sec.Value, identity)
	if errors.Is(err, secrets.ErrCannotUnlock) {
		// The second lock: the value was never locked to this agent.
		return "", i18n.Err("err_secret_not_locked_to", ErrForbidden, name, who)
	}
	if err != nil {
		return "", err
	}
	if err := s.store.Log(store.Entry{Agent: who, Action: "read_secret", Path: name}); err != nil {
		return "", err
	}
	return string(value), nil
}

// InitSecrets sets secrets up, once: it makes the unlock key, which save
// writes into the data folder, and the recovery key, whose private half it
// returns for the person to keep. Fipni keeps only the recovery key's public
// half. It is a person's command: no agent can reach it.
//
// It may run again only where secrets are locked and none are left: the way
// on after the recovery key was lost and the locked secrets were removed.
func InitSecrets(a *store.Access, load func() (string, error), save func(identity string, commit func(recipient string) error) error) (recovery string, err error) {
	setUp := a.SetUpSecrets
	if unlock, _, err := a.SecretsSetup(); err != nil {
		return "", err
	} else if unlock != "" {
		if _, err := readyKeys(a, load); !errors.Is(err, ErrSecretsLocked) {
			return "", store.ErrSecretsSetUp
		}
		if left, err := a.Secrets(); err != nil {
			return "", err
		} else if len(left) > 0 {
			return "", i18n.Err("err_secrets_left", store.ErrSecretsSetUp, len(left))
		}
		setUp = a.ResetSecrets
	}
	unlock, _, err := secrets.NewIdentity()
	if err != nil {
		return "", err
	}
	recovery, recoveryRecipient, err := secrets.NewIdentity()
	if err != nil {
		return "", err
	}
	err = save(unlock, func(unlockRecipient string) error {
		return setUp(unlockRecipient, recoveryRecipient)
	})
	if err != nil {
		return "", err
	}
	return recovery, nil
}

// The states secrets can be in, for the person.
const (
	SecretsOff    = "off"    // never set up
	SecretsReady  = "ready"  // set up, and the unlock key matches
	SecretsLocked = "locked" // set up, but this data folder has no matching unlock key
)

// SecretsState says whether secrets can be used here.
func SecretsState(a *store.Access, load func() (string, error)) (string, error) {
	_, err := readyKeys(a, load)
	switch {
	case err == nil:
		return SecretsReady, nil
	case errors.Is(err, ErrSecretsNotSetUp):
		return SecretsOff, nil
	case errors.Is(err, ErrSecretsLocked):
		return SecretsLocked, nil
	}
	return "", err
}

// The kinds of approval request about secrets. The first two are the
// store's: removing a secret cancels its requests (internal/store).
const (
	ActionChangeSecret  = store.ActionChangeSecret
	ActionGrantSecret   = store.ActionGrantSecret
	ActionUngrantSecret = "ungrant_secret"
)

// ChangeSecret asks a person to change a secret's value. Only its creator may
// ask, and it always waits for a person: the answer is always
// ApprovalNeeded, with the request. The new value is locked at once, to the
// creator and the recovery key, and kept in the request only in that form.
func (s *Service) ChangeSecret(who, name, value string) error {
	return s.refused(who, ActionChangeSecret, name, s.changeSecret(who, name, value))
}

func (s *Service) changeSecret(who, name, value string) error {
	if err := s.allow(who, RightSecretCreate); err != nil {
		return err
	}
	if err := checkSecretValue(value); err != nil {
		return err
	}
	sec, err := s.store.Secret(name)
	if err != nil {
		return err
	}
	if who != sec.Creator {
		return i18n.Err("err_secret_ask_change", ErrForbidden, name)
	}
	k, err := s.ready()
	if err != nil {
		return err
	}
	creator, err := identityFor(s.store.Access, k, who)
	if err != nil {
		return err
	}
	locked, err := secrets.Lock([]byte(value), creator, k.recoveryRecipient)
	if err != nil {
		return err
	}
	return s.ask(who, ActionChangeSecret, store.Record{Path: name, Revision: sec.Version},
		Requested{SecretValue: locked, SecretBytes: len(value)}, ReasonSecret)
}

// AskSecretAccess asks a person to let this agent read a secret's value. It
// always waits for a person.
func (s *Service) AskSecretAccess(who, name string) error {
	return s.refused(who, ActionGrantSecret, name, s.askSecretAccess(who, name))
}

func (s *Service) askSecretAccess(who, name string) error {
	if err := s.allow(who, RightSecretRead); err != nil {
		return err
	}
	sec, err := s.store.Secret(name)
	if err != nil {
		return err
	}
	if canRead(who, sec) {
		return invalid("err_secret_already_yours", name)
	}
	return s.ask(who, ActionGrantSecret, store.Record{Path: name, Revision: sec.Version}, Requested{Reader: who}, ReasonSecret)
}

// unlockValue unlocks a secret's value, or a value locked like it, with the
// identity of its creator or of one of its readers: whoever Fipni holds an
// identity for. Only a person's commands use it, to lock a value again.
func unlockValue(a *store.Access, k keys, sec store.Secret, locked []byte) ([]byte, error) {
	for _, agent := range append([]string{sec.Creator}, sec.Readers...) {
		identity, err := agentIdentity(a, k, agent)
		if errors.Is(err, ErrForbidden) {
			continue // no identity: nothing is locked to it
		}
		if err != nil {
			return nil, err
		}
		value, err := secrets.Unlock(locked, identity)
		if err == nil {
			return value, nil
		}
		if !errors.Is(err, secrets.ErrCannotUnlock) {
			return nil, err
		}
	}
	return nil, i18n.Err("err_no_identity_unlocks", ErrSecretsLocked, sec.Name)
}

// relock locks a value again, to the creator, the given readers and the
// recovery key.
func relock(a *store.Access, k keys, sec store.Secret, value []byte, readers []string) ([]byte, error) {
	to, err := recipientsOf(a, k, sec.Creator, readers)
	if err != nil {
		return nil, err
	}
	return secrets.Lock(value, to...)
}

// checkReader makes sure an agent can be allowed to read a secret.
func checkReader(a *store.Access, sec store.Secret, agent string) error {
	p, err := AgentPrincipal(a, agent)
	if errors.Is(err, store.ErrNoSuchAgent) {
		return invalid("err_no_agent_with_key", agent)
	}
	if err != nil {
		return err
	}
	if canRead(agent, sec) {
		return invalid("err_secret_already_reader", agent, sec.Name)
	}
	if !p.Has(RightSecretRead) {
		return invalid("err_secret_reader_no_right", agent, sec.Name)
	}
	return nil
}

// GrantSecret lets an agent read a secret: the value is unlocked in memory and
// locked again to the new list of readers, and never shown. It is a person's
// command (fipni secrets grant, or fipni approve for an agent's request); no
// agent can reach it. approval is the request it carries out, or 0.
func GrantSecret(a *store.Access, load func() (string, error), name, agent string, approval int64) (store.Secret, error) {
	k, err := readyKeys(a, load)
	if err != nil {
		return store.Secret{}, err
	}
	sec, err := a.Secret(name)
	if err != nil {
		return sec, err
	}
	if err := checkReader(a, sec, agent); err != nil {
		return sec, err
	}
	value, err := unlockValue(a, k, sec, sec.Value)
	if err != nil {
		return sec, err
	}
	locked, err := relock(a, k, sec, value, append(slices.Clone(sec.Readers), agent))
	if err != nil {
		return sec, err
	}
	return a.UpdateSecret(store.SecretUpdate{Name: name, Version: sec.Version, Value: locked, AddReader: agent,
		By: store.Person, Action: ActionGrantSecret, Detail: agent, Approval: approval})
}

// UngrantSecret stops an agent reading a secret from now on: the value is
// locked again without it. What it read before, it may still know.
func UngrantSecret(a *store.Access, load func() (string, error), name, agent string) (store.Secret, error) {
	k, err := readyKeys(a, load)
	if err != nil {
		return store.Secret{}, err
	}
	sec, err := a.Secret(name)
	if err != nil {
		return sec, err
	}
	if !slices.Contains(sec.Readers, agent) {
		return sec, invalid("err_secret_not_reader", agent, name)
	}
	value, err := unlockValue(a, k, sec, sec.Value)
	if err != nil {
		return sec, err
	}
	readers := slices.DeleteFunc(slices.Clone(sec.Readers), func(r string) bool { return r == agent })
	locked, err := relock(a, k, sec, value, readers)
	if err != nil {
		return sec, err
	}
	return a.UpdateSecret(store.SecretUpdate{Name: name, Version: sec.Version, Value: locked, RemoveReader: agent,
		By: store.Person, Action: ActionUngrantSecret, Detail: agent})
}

// ApplySecretRequest carries out an agent's request about a secret, as the
// person approves it: a new value, or a new reader. It is refused if the
// secret has changed since the agent asked, or if the agent no longer has
// access or the right that asking takes.
func ApplySecretRequest(a *store.Access, load func() (string, error), id int64) (store.Secret, error) {
	p, err := a.Approval(id)
	if err != nil {
		return store.Secret{}, err
	}
	if p.State != store.ApprovalPending {
		return store.Secret{}, i18n.Err("err_it_is", store.ErrNotWaiting, p.State)
	}
	what, err := DecodeRequested(p)
	if err != nil {
		return store.Secret{}, err
	}
	sec, err := a.Secret(p.Path)
	if err != nil {
		return sec, err
	}
	if sec.Version != p.Revision {
		return sec, i18n.Err("err_secret_version",
			store.ErrSecretChanged, sec.Name, sec.Version, p.Revision)
	}
	switch p.Action {
	case ActionGrantSecret:
		if what.Reader != p.Agent {
			return sec, i18n.Err("err_request_other_agent", ErrInvalid, id)
		}
		return GrantSecret(a, load, sec.Name, what.Reader, id)
	case ActionChangeSecret:
		if p.Agent != sec.Creator {
			return sec, i18n.Err("err_secret_change_who", ErrForbidden, sec.Name)
		}
		if err := stillMayAsk(a, p.Agent, RightSecretCreate); err != nil {
			return sec, err
		}
		k, err := readyKeys(a, load)
		if err != nil {
			return sec, err
		}
		value, err := unlockValue(a, k, sec, what.SecretValue)
		if err != nil {
			return sec, err
		}
		locked, err := relock(a, k, sec, value, sec.Readers)
		if err != nil {
			return sec, err
		}
		return a.UpdateSecret(store.SecretUpdate{Name: sec.Name, Version: sec.Version, Value: locked,
			By: store.Person, Action: ActionChangeSecret, Detail: p.Agent, Approval: id})
	}
	return sec, i18n.Err("err_request_not_secret", ErrInvalid, id)
}

// RemoveSecret deletes a secret, and cancels the requests about it that still
// wait; it returns their numbers. It is a person's command.
func RemoveSecret(a *store.Access, name string) ([]int64, error) { return a.RemoveSecret(name) }

// IsSecretRequest reports whether an approval request is about a secret.
func IsSecretRequest(p store.Approval) bool {
	return p.Action == ActionChangeSecret || p.Action == ActionGrantSecret
}

// SecretValues unlocks secrets for "fipni run", a person's command, which hands
// them to a program it starts. Each is logged, by name, with the program's
// name, before it is handed out. No agent can reach it.
//
// Only secrets a person has allowed for "fipni run" are handed out (AllowRun).
// If one of them is not, the answer is a *RunNotAllowed that names every such
// secret, and none is unlocked or logged.
func SecretValues(a *store.Access, load func() (string, error), names []string, program string) (map[string]string, error) {
	k, err := readyKeys(a, load)
	if err != nil {
		return nil, err
	}
	var found []store.Secret
	var notAllowed []string
	for _, name := range names {
		sec, err := a.Secret(name)
		if err != nil {
			return nil, i18n.Err("err_pair", name, err)
		}
		if sec.RunAllowed.IsZero() {
			notAllowed = append(notAllowed, name)
		}
		found = append(found, sec)
	}
	if len(notAllowed) > 0 {
		return nil, &RunNotAllowed{notAllowed}
	}
	out := map[string]string{}
	for _, sec := range found {
		value, err := unlockValue(a, k, sec, sec.Value)
		if err != nil {
			return nil, err
		}
		out[sec.Name] = string(value)
	}
	for _, name := range names {
		if err := a.Log(store.Entry{Agent: store.Person, Action: "run_secret", Path: name, Detail: program}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ErrNotTheRecoveryKey means the key given is not this data folder's
// recovery key.
var ErrNotTheRecoveryKey = i18n.Err("err_not_recovery_key")

// RecoverSecrets unlocks locked secrets with the person's recovery key, after
// a restore or a lost unlock key. It makes a new unlock key and a new identity
// for each agent, and locks every value again to them and the recovery key.
// Everything is saved in one step, and the new unlock key's file only takes
// its name once that worked. It returns how many secrets it locked again. It
// is a person's command: no agent can reach it.
func RecoverSecrets(a *store.Access, load func() (string, error), recovery string, save func(identity string, commit func(recipient string) error) error) (int, error) {
	_, err := readyKeys(a, load)
	if err == nil {
		return 0, invalid("err_nothing_to_recover")
	}
	if !errors.Is(err, ErrSecretsLocked) {
		return 0, err
	}
	_, recoveryRecipient, err := a.SecretsSetup()
	if err != nil {
		return 0, err
	}
	recovery = strings.TrimSpace(recovery)
	if got, err := secrets.RecipientOf(recovery); err != nil || got != recoveryRecipient {
		return 0, ErrNotTheRecoveryKey
	}
	unlock, unlockRecipient, err := secrets.NewIdentity()
	if err != nil {
		return 0, err
	}

	all, err := a.Secrets()
	if err != nil {
		return 0, err
	}
	recipients := map[string]string{}
	var identities []store.AgentIdentity
	var relocked []store.Relocked
	for _, listed := range all {
		sec, err := a.Secret(listed.Name)
		if err != nil {
			return 0, err
		}
		value, err := secrets.Unlock(sec.Value, recovery)
		if err != nil {
			return 0, i18n.Err("err_recovery_cannot_unlock", sec.Name, err)
		}
		to := []string{recoveryRecipient}
		for _, agent := range append([]string{sec.Creator}, sec.Readers...) {
			if recipients[agent] == "" {
				identity, recipient, err := secrets.NewIdentity()
				if err != nil {
					return 0, err
				}
				locked, err := secrets.Lock([]byte(identity), unlockRecipient)
				if err != nil {
					return 0, err
				}
				recipients[agent] = recipient
				identities = append(identities, store.AgentIdentity{Agent: agent, Recipient: recipient, Locked: locked})
			}
			to = append(to, recipients[agent])
		}
		locked, err := secrets.Lock(value, to...)
		if err != nil {
			return 0, err
		}
		relocked = append(relocked, store.Relocked{Name: sec.Name, Version: sec.Version, Value: locked})
	}
	err = save(unlock, func(newRecipient string) error {
		if newRecipient != unlockRecipient {
			return errors.New("the unlock key saved is not the one made")
		}
		return a.ReplaceUnlockKey(unlockRecipient, identities, relocked)
	})
	return len(relocked), err
}
