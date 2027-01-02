package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fipni-app/fipni/internal/api"
	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// access opens the agent list and activity log. This works while the server
// runs.
func (e env) access(dir string) (*store.Access, int) {
	a, err := store.OpenAccess(dir)
	if errors.Is(err, fs.ErrNotExist) {
		err = i18n.Err("err_pair", dir, errNoData)
	}
	if err != nil {
		return nil, e.failed(err)
	}
	return a, exitOK
}

func (e env) when(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// typed is a flag that remembers whether it was given at all.
type typed struct {
	text  string
	given bool
}

func (t *typed) String() string     { return t.text }
func (t *typed) Set(v string) error { t.text, t.given = v, true; return nil }

// empty says that it was given with nothing in it.
func (t typed) empty() bool { return t.given && t.text == "" }

// invite is "fipni invite NAME".
func (e env) invite(args []string) int {
	var life time.Duration
	var replace bool
	var rightsArg typed
	dir, rest, ok := e.parse("invite", args, 1, func(f *flag.FlagSet) {
		f.DurationVar(&life, "expires", core.DefaultInviteLife, "")
		f.BoolVar(&replace, "replace", false, "")
		f.Var(&rightsArg, "rights", "")
	})
	if !ok {
		return exitUsage
	}
	var rights []string
	var err error
	if rightsArg.given {
		if rights, err = core.ParseRights(rightsArg.text); err != nil {
			return e.failed(err)
		}
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	// With no --rights, a name Fipni knows keeps its rights: they grow only
	// when they are typed.
	kept := false
	if !rightsArg.given {
		if rights, kept, err = core.RightsToKeep(a, rest[0]); err != nil {
			return e.failed(err)
		}
	}
	// The person holds every right, so any set can be given here.
	invite, expires, err := core.Invite(a, store.Person, rest[0], life, replace, rights)
	if errors.Is(err, store.ErrAgentExists) {
		fmt.Fprintln(e.stderr, e.text.T("invite_exists", rest[0]))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	// The code is the one secret Fipni ever shows: the person has to pass it on.
	// It works once and expires.
	e.say("invite_made", rest[0], e.when(expires))
	if kept {
		e.say("invite_rights_kept", strings.Join(rights, ","), rest[0])
	} else {
		e.say("invite_rights", strings.Join(rights, ","))
	}
	e.sayText(invite)
	e.sayHowToConnect(dir, rest[0])
	return exitOK
}

// agents is "fipni agents".
func (e env) agents(args []string) int {
	dir, _, ok := e.parse("agents", args, 0)
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	all, err := a.Agents()
	if err != nil {
		return e.failed(err)
	}
	stops, err := a.Stops()
	if err != nil {
		return e.failed(err)
	}
	paused := map[string]store.Stop{}
	for _, s := range stops {
		if s.Agent == "" {
			e.say("agents_stopped", e.when(s.Since), s.By)
		} else {
			paused[s.Agent] = s
		}
	}
	if len(all) == 0 {
		e.say("agents_none")
		return exitOK
	}
	for _, g := range all {
		var state string
		switch {
		case !g.Revoked.IsZero():
			state = e.text.T("agent_revoked", e.when(g.Revoked))
		case g.HasKey:
			state = e.text.T("agent_active", e.when(g.LastSeen), e.when(g.LastSession))
		case g.Invited.IsZero():
			state = e.text.T("agent_no_key")
		}
		if !g.Invited.IsZero() {
			state = strings.TrimSpace(state + " " + e.text.T("agent_invited", e.when(g.Invited)))
		}
		if s, ok := paused[g.Name]; ok {
			state = strings.TrimSpace(state + " " + e.text.T("agent_paused", e.when(s.Since), g.Name))
		}
		fmt.Fprintf(e.stdout, "  %-20s %s\n", g.Name, state)
		if g.Rights != "" {
			fmt.Fprintf(e.stdout, "  %-20s %s\n", "", e.text.T("agent_rights", g.Rights, g.InvitedBy))
		}
		if g.InviteRights != "" {
			fmt.Fprintf(e.stdout, "  %-20s %s\n", "", e.text.T("agent_invite_rights", g.InviteRights, g.InviteBy))
		}
	}
	return exitOK
}

// revoke is "fipni revoke NAME".
func (e env) revoke(args []string) int {
	dir, rest, ok := e.parse("revoke", args, 1)
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	cancelled, err := a.Revoke(rest[0])
	if err != nil {
		return e.failed(err)
	}
	e.say("revoked", rest[0])
	e.sayRequests("revoked_cancelled", cancelled)
	return exitOK
}

// activity is "fipni log".
func (e env) activity(args []string) int {
	var agent string
	var limit int
	dir, _, ok := e.parse("log", args, 0, func(f *flag.FlagSet) {
		f.StringVar(&agent, "agent", "", "")
		f.IntVar(&limit, "limit", 50, "")
	})
	if !ok || limit < 1 {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	entries, err := a.Activity(agent, limit)
	if err != nil {
		return e.failed(err)
	}
	if len(entries) == 0 {
		e.say("log_none")
	}
	// Oldest first reads like a story. Text from callers is quoted, so it
	// cannot send control codes to the terminal. The agent's name and the
	// action are Fipni's own words and are printed as they are; if the log
	// holds anything else there, that is quoted too.
	for i := len(entries) - 1; i >= 0; i-- {
		x := entries[i]
		line := fmt.Sprintf("%s  %-12s %s", e.when(x.At), logWord(x.Agent), logWord(x.Action))
		if x.Path != "" {
			line += fmt.Sprintf(" %q", x.Path)
		}
		if x.Revision > 0 {
			line += fmt.Sprintf(" r%d", x.Revision)
		}
		if x.Detail != "" {
			line += fmt.Sprintf(" (%q)", x.Detail)
		}
		fmt.Fprintln(e.stdout, line)
	}
	return exitOK
}

// logWord returns an agent's name or an action from the activity log, for
// printing: as it is when it is plain (small English letters, digits, "-" and
// "_", with "refused " allowed once in front), and quoted otherwise, so that
// every entry stays one line that says what it is.
func logWord(word string) string {
	if strings.Trim(strings.TrimPrefix(word, "refused "), "abcdefghijklmnopqrstuvwxyz0123456789-_") == "" {
		return word
	}
	return fmt.Sprintf("%q", word)
}

// safeURL accepts https addresses, and plain http only for this computer, so a
// code and key are never sent unencrypted over a network.
func safeURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return nil, i18n.Err("err_join_address", raw)
	}
	// All of 127.x.x.x is this computer, and "listen" takes each of them (config.CheckLocal).
	// The name localhost is not enough: a name can lead elsewhere.
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return nil, i18n.Err("err_join_https")
	}
	return u, nil
}

// checkSave says what is wrong with --save, if it can tell before the file is
// made: it exists (a file, a link or a folder), or its folder does not. Other
// problems, such as no right to write there, are left to the open itself.
func checkSave(command, save string) error {
	_, err := os.Lstat(save)
	if err == nil {
		return saveProblem(command, save, fs.ErrExist)
	}
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(filepath.Dir(save)); errors.Is(err, fs.ErrNotExist) {
			return saveProblem(command, save, err)
		}
	}
	return nil
}

// saveProblem turns a reason the key file cannot be made into words that say
// what to do. command is what was typed: "join" or "connect". Each says the
// code was not used, which holds: the code is sent only after the file is made.
// Other errors keep the operating system's words.
// Whatever has the name already fails the open as "exists" (newPrivate). With a
// slash after the name, Linux says "is a directory", also of a file: both get
// the same words.
func saveProblem(command, save string, err error) error {
	switch {
	case errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.EISDIR):
		if info, statErr := os.Lstat(save); statErr == nil && info.IsDir() {
			folder := filepath.Clean(save)
			if !strings.HasSuffix(folder, string(filepath.Separator)) {
				folder += string(filepath.Separator)
			}
			return i18n.Err("err_join_save_folder", save, folder)
		}
		return i18n.Err("err_join_save_exists", save, command, command)
	case errors.Is(err, fs.ErrNotExist):
		return i18n.Err("err_join_save_no_folder", filepath.Dir(save))
	}
	return err
}

// neverConnected reports whether no connection to Fipni was made at all, so
// the code surely never left this computer: it was refused, the name or the
// route was not found, or the time ran out before anything answered (a
// computer that is off, or a firewall that drops the packets). connected says
// whether a connection was ever made: after one the code may have reached
// Fipni, and no later failure (a timeout, a broken reply) can say it was not used.
func neverConnected(err error, connected bool) bool {
	var op *net.OpError
	var timeout interface{ Timeout() bool }
	return !connected && (errors.As(err, &op) && op.Op == "dial" || errors.As(err, &timeout) && timeout.Timeout())
}

// joinTimeout is how long fipni join waits for Fipni, and joinDial how it
// connects: http.DefaultTransport's dialer. Variables, so a test can make a
// connection that never comes.
var (
	joinTimeout = 30 * time.Second
	joinDial    = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
)

// caller speaks to Fipni for "join" and "connect". It trusts the certificates in
// pool, or, with none, those that this computer trusts anyway.
func caller(pool *x509.CertPool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = joinDial
	if pool != nil {
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: transport, Timeout: joinTimeout,
		// A redirect could carry the code somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// poolFrom holds the certificates in the file that --ca names.
func poolFrom(caFile string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, i18n.Err("err_join_no_cert", caFile)
	}
	return pool, nil
}

// join is "fipni join": run on the agent's computer. It reads the invite code
// from standard input and saves the key to a new file without showing it.
func (e env) join(ctx context.Context, args []string) int {
	var address, save string
	var caFile typed
	flags := flag.NewFlagSet("join", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&address, "url", "", "")
	flags.Var(&caFile, "ca", "")
	flags.StringVar(&save, "save", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || address == "" || save == "" || caFile.empty() {
		fmt.Fprintln(e.stderr, e.text.T("usage"))
		return exitUsage
	}
	u, err := safeURL(address)
	if err != nil {
		return e.failed(err)
	}
	var pool *x509.CertPool
	if caFile.given {
		cert, err := fullPath(caFile.text)
		if err != nil {
			return e.failed(err)
		}
		if pool, err = poolFrom(cert); err != nil {
			return e.failed(err)
		}
	}
	save, err = fullPath(save)
	if err != nil {
		return e.failed(err)
	}
	// What is wrong with --save is said before the code is asked for, so a
	// person learns it before pasting a code.
	if err := checkSave("join", save); err != nil {
		return e.failed(err)
	}
	agent, _, err := e.trade(ctx, caller(pool), u.Scheme+"://"+u.Host, "join", save)
	if err != nil {
		return e.failed(err)
	}
	e.say("joined", agent, save)
	e.warnOpen(save)
	return exitOK
}

// warnOpen says so when others on this computer may be able to open the file with a key: one
// that was there before, or one on a drive that keeps no rights. It is no more than a warning,
// as it cannot always be told. Linux inside Windows, for one, shows Windows' own files as open
// to everybody, whatever their list says.
func (e env) warnOpen(save string) {
	if alone, err := private(save); err != nil || !alone {
		fmt.Fprintln(e.stderr, e.text.T("key_open", save, thisShell.closeFile(save)))
	}
}

// trade asks for an invite code, trades it at address for a key, and saves the key in a
// new file, without showing it. command is what was typed, for the words of an error.
func (e env) trade(ctx context.Context, client *http.Client, address, command, save string) (agent, key string, err error) {
	fmt.Fprintln(e.stderr, e.text.T("join_ask"))
	line, err := e.typedLine()
	code := strings.TrimSpace(line)
	if code == "" {
		return "", "", errors.Join(i18n.Err("err_no_invite_code"), err)
	}
	if !auth.LooksLikeInviteCode(code) {
		return "", "", store.ErrBadInvite
	}

	// The file is made before the code is used up, so a key can never be
	// issued and then have nowhere to go. An existing file is never replaced.
	// This, not checkSave, is the real guard: a file could appear in between.
	file, err := newPrivate(save)
	if err != nil {
		return "", "", saveProblem(command, save, err)
	}
	saved := false
	defer func() {
		file.Close()
		if !saved {
			os.Remove(save)
		}
	}()

	body, err := json.Marshal(map[string]string{"code": code})
	if err != nil {
		return "", "", err
	}
	// Whether a connection was ever made: a dial that fails or never finishes
	// leaves it false, and then the code never left this computer. And whether
	// one was ready for the code: from then on, Fipni may have it. "connect" has
	// one open already, and then only GotConn is told.
	var connected, ready atomic.Bool
	trace := &httptrace.ClientTrace{ConnectDone: func(_, _ string, err error) {
		if err == nil {
			connected.Store(true)
		}
	}, GotConn: func(httptrace.GotConnInfo) { ready.Store(true) }}
	request, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost, address+api.JoinPath, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	request.Header.Set("Content-Type", "application/json")
	reply, err := client.Do(request)
	if err != nil {
		if ready.Load() {
			return "", "", i18n.Err("err_join_unknown", err)
		}
		if neverConnected(err, connected.Load()) {
			return "", "", i18n.Err("err_join_no_answer", address)
		}
		return "", "", err
	}
	defer reply.Body.Close()
	var out struct {
		Agent string `json:"agent"`
		Key   string `json:"key"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(reply.Body, 64<<10)).Decode(&out); err != nil {
		return "", "", i18n.Err("err_join_unknown", i18n.Err("err_join_reply", reply.StatusCode, err))
	}
	if reply.StatusCode != http.StatusCreated {
		return "", "", i18n.Err("err_join_refused", reply.StatusCode, theirWords(out.Error.Message, code))
	}
	if !auth.LooksLikeKey(out.Key) || !store.ValidAgentName(out.Agent) {
		return "", "", i18n.Err("err_join_odd_reply", address)
	}
	if _, err := file.WriteString(out.Key + "\n"); err != nil {
		return "", "", err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return "", "", err
	}
	saved = true
	return out.Agent, out.Key, nil
}
