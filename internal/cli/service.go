package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/service"
	"github.com/fipni-app/fipni/internal/whocan"
)

// The two kinds of service. Tests put their own in their place, so that no test
// touches a service of the computer it runs on.
var (
	ownService    = service.OwnUser
	justMeService = service.JustMe
)

// serviceCommand is "fipni service": it makes Fipni start by itself. With sudo
// it is about the service under Fipni's own user, and without it about the
// person's own (--just-me).
//
// Windows has no sudo, but windows that are opened as the administrator. Such a window is
// still the same person's, so there both kinds are at hand: the person's own with
// --just-me, or when it is the only one that is installed.
//
// It is the one command the administrator may run (see Run), because only the
// administrator can make a user and a service for the whole computer. As the
// administrator it opens nothing in the data folder but config.json, to read it.
func (e env) serviceCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || !slices.Contains([]string{"install", "status", "restart", "stop", "uninstall"}, args[0]) {
		fmt.Fprintln(e.stderr, e.text.T("service_usage"))
		return exitUsage
	}
	word := args[0]
	flags := flag.NewFlagSet("service "+word, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	justMe := flags.Bool("just-me", false, "")
	var data typed
	var asJSON bool
	switch word {
	case "install":
		flags.Var(&data, "data", "")
	case "status":
		flags.BoolVar(&asJSON, "json", false, "")
	}
	if err := flags.Parse(args[1:]); err != nil {
		fmt.Fprintln(e.stderr, e.text.T("failed", e.text.Error(err)))
		return exitUsage
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(e.stderr, e.text.T("unexpected_argument", flags.Arg(0)))
		return exitUsage
	}

	mine, noneMine := justMeService(e.getenv)
	administrator := administrator()
	both := administrator && noneMine == nil && mine.Where().Stays
	own, err := ownService()
	// In a window of Windows' the administrator is still the person, whose folders were not
	// found. That is the reason then, and it is told below.
	lost := err == nil && own.Where().Words != "" && noneMine != nil
	if administrator && *justMe && !both && !lost {
		// It would be a service of the administrator's, with every power there is.
		return e.failed(i18n.Err("err_service_just_me_root"))
	}
	if err != nil {
		return e.failed(err)
	}
	if data.given && !*justMe {
		return e.failed(i18n.Err("err_service_data", own.Where().Home))
	}
	if data.given && data.text == "" {
		// Such as --data "$WIKI" with nothing in WIKI: not a wish for the usual folder.
		return e.failed(i18n.Err("err_service_data_empty"))
	}
	if noneMine != nil {
		if *justMe {
			return e.failed(noneMine)
		}
		mine = notKnown{words: own.Where().Words, why: noneMine}
	}

	if word == "status" {
		none, asked := "service_none", []service.Service{own, mine}
		switch {
		case *justMe:
			asked = asked[1:]
		case administrator && !both:
			none, asked = "service_none_own", asked[:1]
		}
		if asJSON {
			return e.serviceJSON(ctx, asked)
		}
		return e.serviceStatus(ctx, none, asked...)
	}
	s := own
	if both && !*justMe && word != "install" {
		there, err := own.State(ctx)
		if err != nil {
			return e.failed(err)
		}
		if !there.Installed {
			*justMe = true
		}
	}
	if !administrator || *justMe {
		s = mine
		if !*justMe || word != "install" {
			if code := e.servicePersonal(ctx, word, *justMe, own, mine); code != exitOK {
				return code
			}
		}
	}
	switch word {
	case "install":
		folder := data.text
		if *justMe && !data.given {
			// FIPNI_DATA in the shell is where a new one keeps its data. One that is
			// there has its folder, and is only upgraded.
			state, err := s.State(ctx)
			if err != nil {
				return e.failed(err)
			}
			if !state.Installed || state.NoFile {
				folder = e.getenv("FIPNI_DATA")
			}
		}
		return e.serviceInstall(ctx, s, folder)
	case "restart":
		start := time.Now()
		listens, err := s.Restart(ctx)
		if err != nil {
			return e.serviceFailed(ctx, s, start, err)
		}
		e.serviceUp(s.Where(), listens)
		if warning := e.programWarning(s.Where()); warning != "" {
			fmt.Fprintln(e.stdout)
			fmt.Fprintln(e.stdout, warning)
		}
		return exitOK
	case "stop":
		return e.serviceStop(ctx, s)
	}
	return e.serviceUninstall(ctx, s)
}

// notKnown is a person's own service when nobody can say where it would be, such as without a
// home folder. That does not hide the one for the whole computer. This one is asked how it is
// like any other, and answers why that is not known, so nothing goes on to change it.
type notKnown struct {
	service.Service // none: only the two below are asked
	words           string
	why             error
}

func (n notKnown) Where() service.Places {
	return service.Places{Commands: service.Commands{Words: n.words}}
}

func (n notKnown) State(context.Context) (service.State, error) { return service.State{}, n.why }

// servicePersonal makes sure that what a person types without sudo is about a
// service of their own. When there is none, it says what to type instead.
func (e env) servicePersonal(ctx context.Context, word string, justMe bool, own, mine service.Service) int {
	state, err := mine.State(ctx)
	// Without its file nobody knows which data folder it has. So there is nothing to
	// upgrade, only something to stop.
	if err == nil && state.Installed && !(state.NoFile && word == "install") {
		return exitOK
	}
	words := mine.Where().Words
	if there, ownErr := own.State(ctx); !justMe && ownErr == nil && there.Installed {
		program := installedProgram(own.Where())
		if word == "install" { // the program to put there is this one
			program = thisProgram()
		}
		if words == "" {
			program = "sudo " + program
		}
		fmt.Fprintln(e.stderr, e.text.T(e.text.Pick("service_use_sudo", words), program+" service "+word))
		return exitFailed
	}
	switch {
	case word == "install":
		fmt.Fprintln(e.stderr, e.text.T(e.text.Pick("service_choose", words), thisProgram()))
		return exitFailed
	case err != nil:
		return e.failed(err)
	}
	return e.failed(service.ErrNotInstalled)
}

func (e env) serviceInstall(ctx context.Context, s service.Service, data string) int {
	start := time.Now()
	where := s.Where()
	done, err := s.Install(ctx, e.text.Lang(), data, func(key string, args ...any) { e.say(e.text.Pick(key, where.Words), args...) })
	if err != nil {
		return e.serviceFailed(ctx, s, start, err)
	}
	if done.Same {
		e.say("service_same")
	}
	where = s.Where() // the service file is there by now, and says where the data is
	if len(done.Listens) > 0 {
		e.serviceUp(where, done.Listens)
	}
	if state, err := s.State(ctx); err == nil {
		fmt.Fprintln(e.stdout, e.serviceStarts(where, state))
	}
	if !where.Own {
		fmt.Fprintln(e.stdout)
		e.say("service_just_me_warning")
	} else if warning := e.programWarning(where); warning != "" {
		fmt.Fprintln(e.stdout)
		fmt.Fprintln(e.stdout, warning)
	}
	if where.Warning != "" {
		fmt.Fprintln(e.stdout)
		e.say(where.Warning)
	}
	if done.New {
		fmt.Fprintln(e.stdout)
		if where.Own {
			e.say(e.text.Pick("service_next_own", where.Words), where.Program, where.Data, where.AsOwn, where.Top)
		} else {
			e.say(e.text.Pick("service_next_me", where.Words), installedProgram(where), where.Data, dataOption(where), service.PowerShell(where.Top))
		}
	}
	return exitOK
}

// programWarning is what a person is told when somebody other than the administrator could put
// another program in the place of the one that runs under Fipni's own user, or "". It helps
// against a mistake, such as a folder that was opened to others. It cannot help against a
// program that was exchanged already: that one would say what it likes.
func (e env) programWarning(where service.Places) string {
	if !where.Own {
		return ""
	}
	path, err := whocan.Changeable(where.Program)
	if err != nil || path == "" {
		return ""
	}
	return e.text.T("program_changeable", path)
}

// serviceUp says where Fipni takes connections, and what lets other computers through to
// it where the system's firewall may not.
func (e env) serviceUp(where service.Places, listens []string) {
	e.say("service_up", strings.Join(listens, ", "))
	for _, at := range listens {
		if to, err := netip.ParseAddrPort(at); err == nil && !to.Addr().IsLoopback() && where.Firewall != "" {
			e.say("service_firewall", fmt.Sprint(where.Firewall, to.Port()))
			return // Fipni has one address for other computers
		}
	}
}

// serviceFailed says why an install or a restart did not work. When Fipni was
// started and did not stay up, the reason is in what it wrote.
func (e env) serviceFailed(ctx context.Context, s service.Service, start time.Time, err error) int {
	stopped := errors.Is(err, service.ErrStopped)
	if stopped {
		// How soon the computer tries again is not the same everywhere.
		fmt.Fprintln(e.stderr, e.text.T("failed", e.text.T(e.text.Pick("err_service_stopped", s.Where().Words))))
	} else {
		e.failed(err)
	}
	if !stopped && !errors.Is(err, service.ErrSlow) {
		return exitFailed
	}
	if lines := s.Messages(ctx, start); len(lines) > 0 {
		fmt.Fprintln(e.stderr, e.text.T("service_messages"))
		for _, line := range lines {
			fmt.Fprintln(e.stderr, "  "+visible(line))
		}
	}
	fmt.Fprintln(e.stderr, e.text.T("service_more_messages", s.Where().Messages))
	return exitFailed
}

// serviceStop turns Fipni off, and says until when and how to turn it on again.
func (e env) serviceStop(ctx context.Context, s service.Service) int {
	where := s.Where()
	if err := s.Stop(ctx); err != nil {
		return e.failed(err)
	}
	e.say("service_off")
	if state, err := s.State(ctx); err == nil {
		fmt.Fprintln(e.stdout, e.serviceStarts(where, state))
	}
	on := installedProgram(where) + " service restart"
	if where.Own && where.Words == "" {
		on = "sudo " + on
	} else if where.Stays {
		on += " --just-me" // the administrator's window may have both kinds
	}
	e.say("service_turn_on", on)
	return exitOK
}

// serviceJSON tells other programs how each installed service among these is, such as the
// tray, which has no code of Fipni's to find out. It succeeds whenever that can be told.
func (e env) serviceJSON(ctx context.Context, services []service.Service) int {
	type shown struct {
		Own     bool       `json:"own"` // under Fipni's own user
		Is      string     `json:"is"`
		Since   *time.Time `json:"since,omitempty"`
		Starts  string     `json:"starts"`
		Listens []string   `json:"listens,omitempty"`
	}
	all := []shown{} // and not null
	var failure error
	for _, s := range services {
		state, err := s.State(ctx)
		if err != nil {
			failure = err
			continue
		}
		if !state.Installed {
			continue
		}
		one := shown{Own: s.Where().Own, Is: state.Is, Starts: state.Starts, Listens: s.Listens(state)}
		if !state.Since.IsZero() {
			one.Since = &state.Since
		}
		all = append(all, one)
	}
	if len(all) == 0 && failure != nil {
		return e.failed(failure)
	}
	text, err := json.Marshal(all)
	if err != nil {
		return e.failed(err)
	}
	fmt.Fprintln(e.stdout, string(text))
	return exitOK
}

func (e env) serviceUninstall(ctx context.Context, s service.Service) int {
	where := s.Where() // the service file says where the data is, so before it goes
	if state, err := s.State(ctx); err == nil && !folderKnown(where, state) {
		where.Data = ""
	}
	kept, err := s.Uninstall(ctx)
	if err != nil {
		return e.failed(err)
	}
	e.say(e.text.Pick("service_removed", where.Words), where.File)
	if kept != "" {
		e.say(e.text.Pick("service_removed_kept", where.Words), kept)
	}
	fmt.Fprintln(e.stdout)
	if where.Own {
		e.say(e.text.Pick("service_left_own", where.Words), where.Program, service.Name, where.Home, where.Delete)
	} else {
		e.say(e.text.Pick("service_left_me", where.Words), installedProgram(where), cmp.Or(where.Data, "?"), dataOption(where), where.Program)
	}
	return exitOK
}

// folderKnown says whether a service has its data where Places says. A person may have
// chosen another folder for their own one, and only its service file knows.
func folderKnown(where service.Places, state service.State) bool { return where.Own || !state.NoFile }

// serviceStatus says how each installed service among these is. It succeeds only
// when what is installed also runs, so that a script can ask.
func (e env) serviceStatus(ctx context.Context, none string, services ...service.Service) int {
	code, shown := exitOK, 0
	var failure error
	for _, s := range services {
		state, err := s.State(ctx)
		if err != nil {
			failure = err
			continue
		}
		if !state.Installed {
			continue
		}
		where := s.Where()
		if shown++; shown > 1 {
			fmt.Fprintln(e.stdout)
		}
		if where.Own {
			e.say("service_status_own", service.Name)
		} else {
			e.say("service_status_me")
		}
		if state.Is == service.Running {
			e.say("service_is_running", e.when(state.Since))
		} else {
			e.say(e.text.Pick("service_is_"+state.Is, where.Words))
			code = exitFailed
		}
		fmt.Fprintln(e.stdout, "  "+e.serviceStarts(where, state))
		if where.Data != "" && folderKnown(where, state) {
			e.say("service_data", where.Data)
		}
		fmt.Fprintln(e.stdout, "  "+e.text.T("service_more_messages", where.Messages))
		if !where.Own {
			fmt.Fprintln(e.stdout, "  "+e.text.T("service_just_me_warning"))
		} else if warning := e.programWarning(where); warning != "" {
			fmt.Fprintln(e.stdout, "  "+strings.ReplaceAll(warning, "\n", "\n  "))
		}
	}
	if shown > 0 {
		return code
	}
	if failure != nil {
		return e.failed(failure)
	}
	e.say(none)
	return exitFailed
}

// serviceStarts says when the service starts by itself, and how to turn that on
// when it does not.
func (e env) serviceStarts(where service.Places, state service.State) string {
	switch {
	case state.NoFile && where.Words == "": // there is nothing to turn on until it is written again
		install := shellWord(where.Program) + " service install"
		if where.Own {
			return e.text.T("service_never", "sudo "+install)
		}
		return e.text.T("service_never", install+" --just-me")
	case state.Starts == service.Never:
		return e.text.T("service_never", where.TurnOn)
	case state.Starts == service.AtLogin && where.Always != "":
		return e.text.T("service_at_login") + " " + e.text.T("service_always", where.Always)
	}
	return e.text.T("service_" + state.Starts)
}

// dataOption is what a person's commands need to find the data folder: nothing
// for the usual one.
func dataOption(where service.Places) string {
	if home, err := os.UserHomeDir(); where.Data == "" || err == nil && where.Data == filepath.Join(home, ".fipni") {
		return ""
	}
	if where.Words != "" {
		return " --data " + service.PowerShell(where.Data)
	}
	return " --data " + shellWord(where.Data)
}

// installedProgram is the installed program as it is typed in the shell of its system.
func installedProgram(where service.Places) string {
	if where.Words != "" {
		return powerShell(where.Program)
	}
	return shellWord(where.Program)
}

// thisProgram is the program running now, as it is typed in a shell.
func thisProgram() string {
	program, err := os.Executable()
	if err != nil {
		return "fipni"
	}
	return typedInFull(visible(program))
}

// typedInFull is a program with its folder, as it is typed in this system's shell.
func typedInFull(program string) string {
	if runtime.GOOS == "windows" {
		return powerShell(program)
	}
	return shellWord(program)
}

// powerShell is a program as it is typed in Windows' shell. In quotes it is only a text
// there, and the sign before it has it started.
func powerShell(program string) string { return "& " + service.PowerShell(program) }

// shellWord is text as one word of a command: in quotes when a shell would take
// something in it for more than itself.
func shellWord(text string) string {
	special := func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-+:@,=", r)
	}
	if text != "" && !strings.ContainsFunc(text, special) {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// typedAsOwn is what a person types before one of Fipni's commands, where Fipni runs
// as a user of its own.
func typedAsOwn() string {
	before, program := service.Typed()
	return strings.TrimSpace(before + " " + program)
}

// ownProgram is that program alone.
func ownProgram() string {
	_, program := service.Typed()
	return program
}
