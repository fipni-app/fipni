package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

// secretsCommand is "fipni secrets" (list them) and "fipni secrets init". Both
// work while the server runs: secrets live only in the database.
func (e env) secretsCommand(args []string) int {
	// The word and names may come before or after --data, as in
	// "fipni secrets init --data FOLDER" or "fipni secrets --data FOLDER init".
	// --data is the only option, and the only one that takes a value.
	var options, words []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			words = append(words, args[i])
			continue
		}
		options = append(options, args[i])
		if (args[i] == "--data" || args[i] == "-data") && i+1 < len(args) {
			options = append(options, args[i+1])
			i++
		}
	}
	dir, names, ok := e.parse("secrets", append(options, words...), len(words))
	if !ok {
		return exitUsage
	}
	word := ""
	if len(names) > 0 {
		word, names = names[0], names[1:]
	}
	// How many names each word takes after it.
	if wanted, known := map[string]int{"": 0, "init": 0, "recover": 0, "grant": 2, "ungrant": 2, "auto-grant": 1, "auto-ungrant": 1, "allow-run": 1, "remove": 1}[word]; !known || len(names) != wanted {
		fmt.Fprintln(e.stderr, e.text.T("secrets_usage"))
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	switch word {
	case "init":
		return e.initSecrets(dir, a)
	case "recover":
		return e.recoverSecrets(dir, a)
	case "grant":
		if _, err := core.GrantSecret(a, loadUnlock(dir), names[0], names[1], 0); err != nil {
			return e.failed(err)
		}
		e.say("secret_granted", names[1], names[0])
	case "ungrant":
		if _, err := core.UngrantSecret(a, loadUnlock(dir), names[0], names[1]); err != nil {
			return e.failed(err)
		}
		e.say("secret_ungranted", names[1], names[0])
	case "auto-grant":
		changed, closed, err := core.AutoGrant(a, names[0])
		if err != nil {
			return e.failed(err)
		}
		if changed {
			e.say("auto_grant_on", names[0], names[0])
		} else {
			e.say("auto_grant_already", names[0])
		}
		e.secretCommands("auto_grant_closed", "grant", closed, names[0])
	case "auto-ungrant":
		open, err := core.AutoUngrant(a, names[0])
		if err != nil {
			return e.failed(err)
		}
		e.say("auto_grant_off", names[0])
		e.secretCommands("auto_grant_open", "ungrant", open, names[0])
	case "allow-run":
		return e.allowRun(a, names[0])
	case "remove":
		cancelled, err := core.RemoveSecret(a, names[0])
		if err != nil {
			return e.failed(err)
		}
		e.say("secret_removed", names[0])
		e.sayCancelled(cancelled)
	default:
		return e.listSecrets(dir, a)
	}
	return exitOK
}

func loadUnlock(dir string) func() (string, error) {
	return func() (string, error) { return secrets.LoadUnlockKey(dir) }
}

// secretCommands prints a message, then the command to type for each secret.
// With no secrets it prints nothing.
func (e env) secretCommands(message, word string, secrets []string, agent string) {
	if len(secrets) == 0 {
		return
	}
	e.say(message, agent)
	for _, name := range secrets {
		fmt.Fprintf(e.stdout, "  fipni secrets %s %s %s\n", word, name, agent)
	}
}

// listAutoReaders says which agents have automatic access to new secrets, and
// which are on the list but get none now, and why.
func (e env) listAutoReaders(a *store.Access) error {
	all, err := a.AutoReaders()
	if err != nil {
		return err
	}
	for _, r := range all {
		switch {
		case core.ReadsNewSecrets(r):
			e.say("auto_reader", r.Agent, e.when(r.Since))
		case !r.HasKey:
			e.say("auto_reader_no_key", r.Agent, e.when(r.Since))
		default:
			e.say("auto_reader_no_right", r.Agent, e.when(r.Since))
		}
	}
	return nil
}

func (e env) listSecrets(dir string, a *store.Access) int {
	state, err := core.SecretsState(a, loadUnlock(dir))
	if err != nil {
		return e.failed(err)
	}
	e.say("secrets_state_" + state)
	if err := e.listAutoReaders(a); err != nil {
		return e.failed(err)
	}
	all, err := a.Secrets()
	if err != nil {
		return e.failed(err)
	}
	for _, s := range all {
		run := e.text.T("secret_run_not_allowed")
		if !s.RunAllowed.IsZero() {
			run = e.text.T("secret_run_allowed", e.when(s.RunAllowed))
		}
		fmt.Fprintf(e.stdout, "  %-24s %s; %s\n", s.Name, e.secretLine(s), run)
	}
	return exitOK
}

// secretLine says who made a secret, who else may read it, and its version
// and date. Never its value.
func (e env) secretLine(s store.Secret) string {
	readers := e.text.T("secret_no_readers")
	if len(s.Readers) > 0 {
		readers = strings.Join(s.Readers, ", ")
	}
	return e.text.T("secret_line", s.Creator, readers, s.Version, e.when(s.Updated))
}

// allowRun is "fipni secrets allow-run NAME": the person lets "fipni run" hand
// one secret to the programs it starts. An agent is often who suggests the
// command, so it first shows what the secret is, with a hint when its name
// looks like a variable that programs obey, and then asks. Only the answer
// yes allows it, and no option answers in the person's place.
func (e env) allowRun(a *store.Access, name string) int {
	s, err := a.Secret(name)
	if err != nil {
		return e.failed(err)
	}
	if !s.RunAllowed.IsZero() {
		e.say("allow_run_already", name, e.when(s.RunAllowed))
		return exitOK
	}
	e.say("allow_run_secret", name, e.secretLine(s))
	e.say("allow_run_what", name, name)
	if core.ObeyedByPrograms(name) {
		e.say("allow_run_hint", name, name)
	}
	fmt.Fprintln(e.stderr, e.text.T("allow_run_ask", name))
	line, err := bufio.NewReader(io.LimitReader(e.stdin, 4096)).ReadString('\n')
	if line == "" {
		// Nothing was typed at all: there was nobody to ask.
		return e.failed(errors.Join(i18n.Err("err_nothing_typed"), ignoreEOF(err)))
	}
	if !slices.Contains(strings.Fields(e.text.T("answers_yes")), strings.ToLower(strings.TrimSpace(line))) {
		e.say("allow_run_no", name)
		return exitOK
	}
	if _, err := core.AllowRun(a, name, s.Created); err != nil {
		return e.failed(err)
	}
	e.say("allow_run_done", name, name)
	return exitOK
}

// ignoreEOF drops the error that only says the input ended.
func ignoreEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (e env) initSecrets(dir string, a *store.Access) int {
	recovery, err := core.InitSecrets(a, loadUnlock(dir), func(identity string, commit func(string) error) error {
		return secrets.SaveUnlockKey(dir, identity, commit)
	})
	if errors.Is(err, store.ErrSecretsSetUp) {
		if state, _ := core.SecretsState(a, loadUnlock(dir)); state == core.SecretsLocked {
			fmt.Fprintln(e.stderr, e.text.T("secrets_init_locked"))
		} else {
			fmt.Fprintln(e.stderr, e.text.T("secrets_already"))
		}
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	// The recovery key is the one secret this command shows: the person must
	// keep it, and Fipni keeps no copy.
	e.say("secrets_init_done")
	fmt.Fprintf(e.stdout, "\n    %s\n\n", recovery)
	e.say("secrets_init_keep")
	return exitOK
}

// recoverSecrets is "fipni secrets recover": it reads the recovery key from
// the keyboard (never from the command line, where it would be kept in the
// shell's history) and unlocks locked secrets with it.
func (e env) recoverSecrets(dir string, a *store.Access) int {
	fmt.Fprintln(e.stderr, e.text.T("secrets_recover_ask"))
	line, err := bufio.NewReader(io.LimitReader(e.stdin, 4096)).ReadString('\n')
	if strings.TrimSpace(line) == "" {
		return e.failed(errors.Join(i18n.Err("err_no_recovery_key"), err))
	}
	n, err := core.RecoverSecrets(a, loadUnlock(dir), line, func(identity string, commit func(string) error) error {
		return secrets.SaveUnlockKey(dir, identity, commit)
	})
	if errors.Is(err, core.ErrNotTheRecoveryKey) {
		fmt.Fprintln(e.stderr, e.text.T("error_not_the_recovery_key"))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	e.say("secrets_recovered", n)
	return exitOK
}
