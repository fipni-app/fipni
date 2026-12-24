package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/server"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/tlscert"
	"github.com/fipni-app/fipni/internal/whocan"
)

type env struct {
	getenv         func(string) string
	text           i18n.Printer
	stdin          io.Reader
	stdout, stderr io.Writer
}

func (e env) say(key string, args ...any) { fmt.Fprintln(e.stdout, e.text.T(key, args...)) }

// sayCancelled names the waiting requests that removing a secret or a rule
// pack cancelled, if there were any.
func (e env) sayCancelled(ids []int64) { e.sayRequests("removed_cancelled", ids) }

// sayRequests says a sentence that names requests by their numbers, if there
// are any.
func (e env) sayRequests(key string, ids []int64) {
	if len(ids) == 0 {
		return
	}
	numbers := make([]string, len(ids))
	for i, id := range ids {
		numbers[i] = "#" + strconv.FormatInt(id, 10)
	}
	e.say(key, strings.Join(numbers, ", "))
}

func (e env) failed(err error) int {
	if errors.Is(err, store.ErrInUse) {
		fmt.Fprintln(e.stderr, e.text.T("in_use"))
	} else {
		fmt.Fprintln(e.stderr, e.text.T("failed", e.text.Error(err)))
	}
	return exitFailed
}

// parse reads "--data FOLDER" and exactly `wanted` further arguments (-1: any
// number). The data folder is --data, else FIPNI_DATA, else ".fipni" in the home
// folder.
//
// The program that is installed on Windows uses the service's folder instead of the last
// two.
func (e env) parse(command string, args []string, wanted int, more ...func(*flag.FlagSet)) (dir string, rest []string, ok bool) {
	var data typed
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Var(&data, "data", "")
	for _, add := range more {
		add(flags)
	}
	if err := flags.Parse(args); err != nil {
		fmt.Fprintln(e.stderr, e.text.T("failed", e.text.Error(err)))
		return "", nil, false
	}
	rest = flags.Args()
	if wanted >= 0 && len(rest) > wanted {
		fmt.Fprintln(e.stderr, e.text.T("unexpected_argument", rest[wanted]))
		return "", nil, false
	}
	if len(rest) < wanted {
		fmt.Fprintln(e.stderr, e.text.T("usage"))
		return "", nil, false
	}
	dir = data.text
	if !data.given {
		installed, err := installedData(e.getenv)
		if err != nil { // and not the folder of the variable, which would be another one
			fmt.Fprintln(e.stderr, e.text.T("failed", e.text.Error(err)))
			return "", nil, false
		}
		dir = cmp.Or(installed, e.getenv("FIPNI_DATA"))
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(e.stderr, e.text.T("failed", e.text.Error(err)))
			return "", nil, false
		}
		dir = filepath.Join(home, ".fipni")
	}
	if !e.hold(dir) {
		return "", nil, false
	}
	return dir, rest, true
}

// hold makes sure that a command works in the folder it says and nowhere else (holdData).
func (e env) hold(dir string) bool {
	err := holdData(dir)
	if err != nil {
		fmt.Fprintln(e.stderr, e.text.T("failed", e.text.Error(err)))
	}
	return err == nil
}

// openExisting opens a data folder for a maintenance command. It refuses to
// create one, so that a mistyped folder cannot look like a healthy, empty one.
func openExisting(dir string) (*store.Store, error) {
	if info, err := os.Stat(filepath.Join(dir, "pages")); err != nil || !info.IsDir() {
		return nil, i18n.Err("err_pair", dir, errNoData)
	}
	return store.Open(dir)
}

var errNoData = i18n.Err("err_no_data")

func (e env) report(problems []store.Problem) {
	if len(problems) == 0 {
		e.say("check_ok")
		return
	}
	e.say("check_problems", len(problems))
	for _, p := range problems {
		fmt.Fprintf(e.stdout, "  %q: %s\n", p.File, e.text.T("problem_"+p.Kind))
	}
	e.say("check_help")
}

// sayUpgradeCopies names the copies of the database kept from before upgrades,
// when list is true, and warns if opening the data folder just upgraded the
// database and made no new copy, because one of that name was already there.
// It is called right after the opening: the next one would not know any more.
func (e env) sayUpgradeCopies(s *store.Store, list bool) error {
	copies, err := s.UpgradeCopies()
	if err != nil {
		return err
	}
	if list && len(copies) > 0 {
		e.say("upgrade_copies")
		for _, c := range copies {
			e.say("upgrade_copy", c.Name, e.when(c.Made))
		}
	}
	for _, c := range copies {
		if c.Stood {
			e.say("upgrade_copy_warning", c.Name, e.when(c.Made))
		}
	}
	return nil
}

// maintain runs check, reindex, accept and revert.
func (e env) maintain(command string, args []string) int {
	wanted := 0
	if command == "accept" || command == "revert" {
		wanted = 1
	}
	dir, rest, ok := e.parse(command, args, wanted)
	if !ok {
		return exitUsage
	}
	s, err := openExisting(dir)
	if err != nil {
		return e.failed(err)
	}
	defer s.Close()
	if err := e.sayUpgradeCopies(s, false); err != nil {
		return e.failed(err)
	}

	switch command {
	case "check":
		problems, err := s.Check()
		if err != nil {
			return e.failed(err)
		}
		e.report(problems)
		if len(problems) > 0 {
			return exitFailed
		}
	case "reindex":
		added, problems, err := s.Reindex()
		if err != nil {
			return e.failed(err)
		}
		e.say("reindex_added", added)
		e.report(problems)
		if len(problems) > 0 {
			return exitFailed
		}
	case "accept", "revert":
		do := s.Accept
		if command == "revert" {
			do = s.Revert
		}
		record, kept, err := do(rest[0])
		for _, later := range kept.Later { // named even if the command then fails
			e.say("moved_later_copy", filepath.Join(dir, filepath.FromSlash(later)))
		}
		if err != nil {
			return e.failed(err)
		}
		e.say(command+"_done", record.Path, record.Revision)
		if kept.File != "" {
			e.say("kept_copy", filepath.Join(dir, filepath.FromSlash(kept.File)))
		}
	}
	return exitOK
}

// stopWait is how long a stop waits for the requests that are running: a little
// longer than the server allows for an answer. A variable so that a test can
// shorten it.
var stopWait = 70 * time.Second

// serve runs the server until ctx is cancelled (Ctrl+C).
func (e env) serve(ctx context.Context, args []string) int {
	dir, _, ok := e.parse("serve", args, 0)
	if !ok {
		return exitUsage
	}
	logger := slog.New(slog.NewTextHandler(e.stderr, nil))
	// The lock comes first: everything below assumes we are the only writer.
	s, err := store.Open(dir)
	if err != nil {
		return e.failed(err)
	}
	defer func() {
		// Closing saves the last of the token meter: a failure is logged, not
		// lost.
		if err := s.Close(); err != nil {
			logger.Error("could not close the data folder", "error", err)
		}
	}()
	if err := e.sayUpgradeCopies(s, true); err != nil {
		return e.failed(err)
	}
	settings, err := config.Load(dir)
	if err != nil {
		return e.failed(err)
	}
	every, err := settings.Interval()
	if err != nil {
		return e.failed(err)
	}
	backupDir, err := settings.BackupFolder(dir)
	if err != nil {
		return e.failed(err)
	}
	// A folder that cannot be looked at does not stop the start: the test of
	// the backup folder below reports it (decision 6).
	if inside, err := backup.Inside(backupDir, dir); err == nil && inside {
		return e.failed(i18n.Err("err_pair", "config.json", i18n.Err("err_backup_dir_inside", backupDir)))
	}
	problems, err := s.Check()
	if err != nil {
		return e.failed(err)
	}
	e.report(problems)

	held := func(address string) { e.say("address_held", address) }
	listener, err := server.ListenWhenFree(ctx, settings.Listen, logger, held)
	if err != nil {
		return e.failed(err)
	}
	defer listener.Close()
	// The network address is optional and always encrypted. If it cannot be
	// opened, Fipni does not start: better than agents quietly cut off.
	var network net.Listener
	var certificate *tlscert.Certificate
	certDir := certificateDir(dir)
	if settings.NetworkListen != "" {
		certificate, err = networkCertificate(dir, settings)
		if err != nil {
			return e.failed(err)
		}
		if network, err = server.ListenWhenFree(ctx, settings.NetworkListen, logger, held); err != nil {
			return e.failed(i18n.Err("err_pair", "network_listen", err))
		}
		defer network.Close()
	}

	// One handler for both addresses: the network gets the same checks.
	service := core.New(s, settings)
	service.UseUnlockKey(loadUnlock(dir))
	scheduler := &backup.Scheduler{Store: s, Every: every, Log: logger, Options: backup.Options{
		DataDir: dir, Dir: backupDir, Keep: settings.BackupKeep, Version: Version(), Now: time.Now},
		Handlers: map[string]func([]byte) ([]byte, error){"undo": answerUndo(service), "transfer-owner": answerTransfer(service)}}
	helper := &aiHelper{ctx: ctx, service: service, pages: s, log: logger}
	handler := server.New(service, e.text, logger, Version(), liveSettings(ctx, dir, service, scheduler, helper, logger))
	newWeb := func() *http.Server {
		return &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       time.Minute,
			WriteTimeout:      time.Minute,
			IdleTimeout:       2 * time.Minute,
			MaxHeaderBytes:    16 << 10,
			ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
		}
	}
	web := []*http.Server{newWeb()}

	e.say("serving", "http://"+listener.Addr().String(), dir)
	e.say("mcp_address", "http://"+listener.Addr().String()+"/mcp")
	var at places // where the encrypted address is found
	if network != nil {
		_, port, _ := net.SplitHostPort(network.Addr().String())
		at = networkPlaces(settings, port)
		e.sayNetwork(settings, at, tlscert.File(certDir))
		e.sayUncovered(settings, certificate)
		if certificate.EndsSoon(time.Now()) {
			e.say("cert_ends_soon", e.when(certificate.Expires()))
		}
	} else {
		e.say("network_off")
	}
	if agents, err := s.Agents(); err != nil {
		return e.failed(err)
	} else if len(agents) == 0 {
		e.say("no_agents")
	}
	if err := e.sayWebSetup(s.Access, listener.Addr().String(), at); err != nil {
		return e.failed(err)
	}

	if every > 0 {
		e.say("backups_on", settings.BackupEvery, settings.BackupKeep, backupDir)
		if err := backup.TryFolder(s, backup.Options{DataDir: dir, Dir: backupDir, Now: time.Now}); err != nil {
			e.say("backup_folder_warning", e.text.Error(err))
		}
	} else {
		e.say("backups_off")
	}
	e.say("approvals_" + settings.ApprovalFor)
	if window, limit, _ := settings.Brake(); window > 0 {
		e.say("brake_on", limit, settings.BrakeWindow)
	} else {
		e.say("brake_off")
	}
	if settings.AgentsMayStop {
		e.say("agents_may_stop")
	} else {
		e.say("agents_may_not_stop")
	}
	if settings.AIOn() {
		e.say("ai_on", settings.AIModel, settings.AIAddress())
		e.aiElsewhere(settings)
	} else {
		e.say("ai_off")
	}
	if stop, on, err := s.StoppedFor(""); err != nil {
		return e.failed(err)
	} else if on {
		e.say("serve_stopped", e.when(stop.Since), stop.By)
	}
	if state, err := core.SecretsState(s.Access, loadUnlock(dir)); err != nil {
		return e.failed(err)
	} else {
		e.say("secrets_state_" + state)
	}
	if path, err := programChangeable(); err == nil && path != "" {
		e.say("program_changeable", path)
	}

	// The token meter is added up in memory and saved once a minute. This
	// stops, saving it, only after the servers have finished the requests
	// that were running (they add to it), and before the store is closed,
	// which saves it too: not at Ctrl+C.
	metering, stopMetering := context.WithCancel(context.Background())
	metered := make(chan struct{})
	go func() {
		defer close(metered)
		s.KeepMeter(metering, store.MeterEvery, func(err error) {
			logger.Error("could not save the token meter", "error", err)
		})
	}()
	defer func() {
		stopMetering()
		<-metered
	}()

	// The scheduler stops, finishing any backup, before the store is closed
	// (deferred calls run last-first).
	scheduling, stopScheduling := context.WithCancel(ctx)
	scheduled := make(chan struct{})
	go func() {
		defer close(scheduled)
		scheduler.Run(scheduling)
	}()
	defer func() {
		stopScheduling()
		<-scheduled
	}()

	// The AI helper, only when the person turned it on. It stops, like the
	// scheduler, before the store is closed.
	helper.follow(settings)
	defer helper.close()

	done := make(chan error, 2)
	local := web[0]
	go func() { done <- local.Serve(listener) }()
	if network != nil {
		remote := newWeb()
		remote.TLSConfig = certificate.TLSConfig()
		web = append(web, remote)
		go func() { done <- remote.ServeTLS(network, "", "") }()
	}
	// Whatever ends first, no server may still be using the store afterwards.
	defer func() {
		for _, w := range web {
			w.Close()
		}
	}()
	select {
	case err := <-done:
		return e.failed(err)
	case <-ctx.Done():
	}
	// Let requests that are already running finish before closing the store.
	// What can last longer than others, a download or a test of the AI helper,
	// ends by itself now (settings.Manager.Running).
	wait, cancel := context.WithTimeout(context.Background(), stopWait)
	defer cancel()
	for _, w := range web {
		err := w.Shutdown(wait)
		if errors.Is(err, context.DeadlineExceeded) {
			// Whoever sent it gets no answer, but Fipni stops as it was asked to.
			logger.Warn("a request was still running and was cut off")
			w.Close()
			err = nil
		}
		if err != nil {
			return e.failed(err)
		}
	}
	e.say("stopped")
	return exitOK
}

// programChangeable gives the first file or folder that lets somebody other than
// the administrator put another program in the place of this one, or "" when
// there is none. The user running Fipni counts as somebody else, and so does any
// other user: under a user of its own, Fipni's program must not be a file that
// the person's user, which agents run as, can write to.
func programChangeable() (path string, err error) {
	file, err := os.Executable()
	if err != nil {
		return "", err
	}
	return whocan.Changeable(file)
}
