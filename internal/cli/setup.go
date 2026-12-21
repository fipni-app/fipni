package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// setupCommand is "fipni setup", the setup wizard (M10). An agent runs it on
// this computer and leads the person through it in chat: "fipni setup
// questions" gives the questions, and the agent asks them one at a time.
//
// It only reads and fills in config.json. It never asks about the safety
// settings, invites, rule packs or secrets: the agent running it must not be
// the one who loosens its own locks, so those stay a person's own steps.
func (e env) setupCommand(args []string) int {
	dir, words, ok := e.parse("setup", args, -1)
	if !ok {
		return exitUsage
	}
	if len(words) == 0 {
		fmt.Fprintln(e.stderr, e.text.T("setup_usage"))
		return exitUsage
	}
	// --data may also come after the word ("fipni setup questions --data
	// FOLDER"): the first headless agent to run the wizard tried that first.
	switch word, rest := words[0], words[1:]; word {
	case "questions", "show":
		flags := flag.NewFlagSet("setup "+word, flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		flags.StringVar(&dir, "data", dir, "")
		if err := flags.Parse(rest); err != nil || flags.NArg() > 0 {
			fmt.Fprintln(e.stderr, e.text.T("setup_usage"))
			return exitUsage
		}
		if word == "questions" {
			return e.setupQuestions(dir)
		}
		return e.setupShowAll(dir)
	case "apply":
		return e.setupApply(dir, rest)
	}
	fmt.Fprintln(e.stderr, e.text.T("setup_usage"))
	return exitUsage
}

// setupQuestions prints each question with the value it has now. It reads
// only config.json, so it works before the data folder exists and while Fipni
// runs, and changes nothing.
func (e env) setupQuestions(dir string) int {
	settings, err := config.Load(dir)
	if errors.Is(err, fs.ErrPermission) {
		// An install that runs as its own user: only that user can read it.
		fmt.Fprintln(e.stderr, e.text.T("setup_no_access", dir, "questions"))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	backups, err := settings.BackupFolder(dir)
	if err != nil {
		return e.failed(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err == nil {
		e.say("setup_questions_intro", dir)
	} else {
		e.say("setup_questions_intro_new", dir)
	}
	e.say("setup_questions_agent")
	fmt.Fprintln(e.stdout)
	e.say("setup_q_language", e.text.Lang())
	e.say("setup_q_backup_every", settings.BackupEvery)
	e.say("setup_q_backup_keep", settings.BackupKeep)
	e.say("setup_q_backup_dir", backups)
	network := settings.NetworkListen
	if network == "" {
		network = e.text.T("setup_off")
	}
	e.say("setup_q_network", network, e.list(privateAddresses(), "setup_no_addresses"))
	e.say("setup_q_names", e.list(settings.NetworkNames, "setup_no_names"))
	e.say("setup_q_depth", settings.DepthWarning)
	e.say("setup_q_source_age", settings.SourceMaxAgeDays)
	e.say("setup_q_todo_stale", settings.TodoStaleDays)
	brake := settings.BrakeWindow
	if brake != "off" {
		brake = e.text.T("setup_brake", settings.BrakeChanges, settings.BrakeWindow)
	}
	// The settings' own names and values, so the person knows what to edit.
	e.say("setup_not_asked", settings.ApprovalFor, strconv.FormatBool(settings.AgentsMayStop), brake)
	// The AI helper is the person's too (M11), with its privacy warning, so
	// the agent can tell the person what turning it on would send, and where.
	fmt.Fprintln(e.stdout)
	aiURL := settings.AIAddress()
	if !settings.AIOn() {
		aiURL = e.text.T("setup_off")
	}
	e.say("setup_not_asked_ai", aiURL)
	e.aiElsewhere(settings)
	return exitOK
}

// aiElsewhere warns, when the AI helper is on and ai_url is not this
// computer, that page text leaves this computer.
func (e env) aiElsewhere(settings config.Config) {
	if settings.AIOn() && !settings.AIHere() {
		e.say("ai_elsewhere", settings.AIAddress())
	}
}

// list shows names separated by commas, or the message none when there are
// none.
func (e env) list(names []string, none string) string {
	if len(names) == 0 {
		return e.text.T(none)
	}
	return strings.Join(names, ", ")
}

// interfaceAddrs is this computer's addresses; tests replace it.
var interfaceAddrs = net.InterfaceAddrs

// privateAddresses are the addresses of this computer that network_listen
// would accept, so the person can pick one instead of looking it up.
func privateAddresses() []string {
	addresses, err := interfaceAddrs()
	if err != nil {
		return nil
	}
	var found []string
	for _, a := range addresses {
		network, ok := a.(*net.IPNet)
		if !ok || network.IP.IsLoopback() { // CheckNetwork allows loopback, which no other computer reaches
			continue
		}
		// Shown as it goes before ":8766": an IPv6 address in brackets.
		address := net.JoinHostPort(network.IP.String(), "8766")
		if config.CheckNetwork(address) == nil {
			found = append(found, strings.TrimSuffix(address, ":8766"))
		}
	}
	return found
}

// The options of "fipni setup apply", in the order of the questions, each with
// its setting in config.json.
var setupOptions = []struct{ option, setting string }{
	{"backup-every", "backup_every"},
	{"backup-keep", "backup_keep"},
	{"backup-dir", "backup_dir"},
	{"network-listen", "network_listen"},
	{"network-names", "network_names"},
	{"depth-warning", "depth_warning"},
	{"source-max-age-days", "source_max_age_days"},
	{"todo-stale-days", "todo_stale_days"},
}

// safetyOptions are the settings the wizard never changes, however they are
// written: only a person changes them, by editing config.json.
var safetyOptions = []string{"approval-for", "agents-may-stop", "brake-window", "brake-changes"}

// aiOptions are the AI helper's settings (M11), which the wizard never
// changes either: turning the helper on sends page text to a model, and only
// a person makes that choice.
var aiOptions = []string{"ai-url", "ai-model"}

// setupApply is "fipni setup apply": it fills in the settings the person
// answered and keeps everything else in config.json as it was, the safety
// settings included. What it would write is checked as Fipni checks it at
// startup, and only then written, all at once.
func (e env) setupApply(dir string, args []string) int {
	for _, arg := range args {
		name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		name = strings.ReplaceAll(name, "_", "-")
		if strings.HasPrefix(arg, "-") && slices.Contains(safetyOptions, name) {
			fmt.Fprintln(e.stderr, e.text.T("setup_safety_refused", strings.ReplaceAll(name, "-", "_")))
			return exitFailed
		}
		if strings.HasPrefix(arg, "-") && slices.Contains(aiOptions, name) {
			fmt.Fprintln(e.stderr, e.text.T("setup_ai_refused", strings.ReplaceAll(name, "-", "_")))
			return exitFailed
		}
	}
	flags := flag.NewFlagSet("setup apply", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	answers := map[string]*string{}
	for _, o := range setupOptions {
		answers[o.option] = flags.String(o.option, "", "")
	}
	flags.StringVar(&dir, "data", dir, "") // also after "apply"
	if err := flags.Parse(args); err != nil {
		fmt.Fprintln(e.stderr, e.text.T("failed", e.text.Error(err)))
		return exitUsage
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(e.stderr, e.text.T("unexpected_argument", flags.Arg(0)))
		return exitUsage
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	delete(given, "data")
	if len(given) == 0 {
		fmt.Fprintln(e.stderr, e.text.T("setup_usage"))
		return exitUsage
	}

	file := filepath.Join(dir, config.FileName)
	old, err := os.ReadFile(file)
	switch {
	case errors.Is(err, fs.ErrPermission):
		fmt.Fprintln(e.stderr, e.text.T("setup_no_access", dir, "apply ..."))
		return exitFailed
	case errors.Is(err, fs.ErrNotExist):
		old = nil
	case err != nil:
		return e.failed(err)
	}
	before := config.Default()
	settings := map[string]json.RawMessage{}
	if old != nil {
		// A file Fipni would refuse is the person's to fix: the wizard does not
		// guess what was meant.
		if before, err = config.Parse(old); err != nil {
			fmt.Fprintln(e.stderr, e.text.T("setup_file_broken", e.text.Error(err)))
			return exitFailed
		}
		if err := json.Unmarshal(old, &settings); err != nil {
			return e.failed(err)
		}
	}
	for _, o := range setupOptions {
		if !given[o.option] {
			continue
		}
		value, err := setupValue(o.setting, *answers[o.option])
		if err != nil {
			fmt.Fprintln(e.stderr, e.text.T("setup_bad_number", o.option, *answers[o.option]))
			return exitFailed
		}
		if value == nil {
			delete(settings, o.setting)
		} else {
			settings[o.setting] = value
		}
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return e.failed(err)
	}
	data = append(data, '\n')
	after, err := config.Parse(data)
	if err == nil {
		err = backupsOutside(after, dir)
	}
	if err != nil {
		fmt.Fprintln(e.stderr, e.text.T("setup_refused", e.text.Error(err)))
		return exitFailed
	}

	var changes []string
	for _, o := range setupOptions {
		was, now := e.setupShow(before, dir, o.setting), e.setupShow(after, dir, o.setting)
		if was != now {
			changes = append(changes, fmt.Sprintf("  %s: %s -> %s", o.setting, was, now))
		}
	}
	if len(changes) == 0 && old == nil {
		// A first setup that keeps every default: no file is needed, but the
		// person still has the next steps ahead.
		e.say("setup_defaults_no_file", file)
		fmt.Fprintln(e.stdout)
		e.say("setup_next")
		e.say("setup_next_own_user")
		return exitOK
	}
	if len(changes) == 0 {
		e.say("setup_unchanged", file)
		return exitOK
	}
	if err := writeSettings(dir, file, data); err != nil {
		return e.failed(err)
	}
	e.say("setup_applied", file)
	for _, line := range changes {
		fmt.Fprintln(e.stdout, line)
	}
	fmt.Fprintln(e.stdout)
	e.say("setup_next")
	if after.NetworkListen != "" {
		e.say("setup_next_network")
	}
	// One fixed line, not a guess at how this install runs (the maintainer, M15).
	e.say("setup_next_own_user")
	if after.NetworkListen != "" {
		// A warning, not a refusal: the address may only be missing for now,
		// such as Tailscale's while Tailscale is off.
		host, _, _ := net.SplitHostPort(after.NetworkListen)
		if here := privateAddresses(); !slices.Contains(here, host) && !slices.Contains(here, "["+host+"]") {
			e.say("setup_address_not_here", host)
		}
	}
	return exitOK
}

// setupValue turns an answer into the value config.json holds; nil removes
// the setting, so its default applies.
func setupValue(setting, answer string) (json.RawMessage, error) {
	switch setting {
	case "backup_keep", "depth_warning", "source_max_age_days", "todo_stale_days":
		n, err := strconv.Atoi(strings.TrimSpace(answer))
		if err != nil {
			return nil, err
		}
		return json.Marshal(n)
	case "backup_dir":
		if answer == "default" {
			return nil, nil
		}
	case "network_listen":
		if answer == "off" {
			return nil, nil
		}
	case "network_names":
		var names []string
		for _, name := range strings.Split(answer, ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
		if answer == "none" || len(names) == 0 {
			return nil, nil
		}
		return json.Marshal(names)
	}
	return json.Marshal(answer)
}

// setupShow is a setting's value as the person reads it.
func (e env) setupShow(c config.Config, dir, setting string) string {
	switch setting {
	case "backup_every":
		return c.BackupEvery
	case "backup_keep":
		return strconv.Itoa(c.BackupKeep)
	case "backup_dir":
		folder, err := c.BackupFolder(dir)
		if err != nil {
			return c.BackupDir
		}
		return folder
	case "network_listen":
		if c.NetworkListen == "" {
			return e.text.T("setup_off")
		}
		return c.NetworkListen
	case "network_names":
		return e.list(c.NetworkNames, "setup_no_names")
	case "depth_warning":
		return strconv.Itoa(c.DepthWarning)
	case "source_max_age_days":
		return strconv.Itoa(c.SourceMaxAgeDays)
	case "todo_stale_days":
		return strconv.Itoa(c.TodoStaleDays)
	}
	return ""
}

// backupsOutside refuses a backup folder inside the data folder, as "fipni
// serve" does: losing one would lose both.
func backupsOutside(c config.Config, dir string) error {
	folder, err := c.BackupFolder(dir)
	if err != nil {
		return err
	}
	inside, err := backup.Inside(folder, dir)
	if err == nil && inside {
		err = i18n.Err("err_backup_dir_inside", folder)
	}
	return err
}

// writeSettings replaces config.json all at once: the new settings go to a
// file of their own first, which then takes the old one's place. A crash or a
// full disk leaves the old file whole, never half of each.
func writeSettings(dir, file string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".config.json-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // nothing to remove once it has been renamed
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), file); err != nil {
		return err
	}
	// Without this, a power cut just after could bring back the old file.
	return store.SyncFolder(dir)
}

// setupShowAll is "fipni setup show": every setting with its value now, those
// the wizard fills in apart from the person's own. It only reads.
func (e env) setupShowAll(dir string) int {
	settings, err := config.Load(dir)
	if errors.Is(err, fs.ErrPermission) {
		fmt.Fprintln(e.stderr, e.text.T("setup_no_access", dir, "show"))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	file := filepath.Join(dir, config.FileName)
	if _, err := os.Stat(file); err == nil {
		e.say("setup_show_file", file)
	} else {
		e.say("setup_show_defaults", file)
	}
	for _, o := range setupOptions {
		fmt.Fprintf(e.stdout, "  %-20s %s\n", o.setting, e.setupShow(settings, dir, o.setting))
	}
	fmt.Fprintln(e.stdout)
	aiURL := settings.AIURL
	if aiURL == "" {
		aiURL = e.text.T("setup_off")
	}
	e.say("setup_show_person")
	for _, line := range [][2]string{
		{"approval_for", settings.ApprovalFor},
		{"agents_may_stop", strconv.FormatBool(settings.AgentsMayStop)},
		{"brake_window", settings.BrakeWindow},
		{"brake_changes", strconv.Itoa(settings.BrakeChanges)},
		{"listen", settings.Listen},
		{"ai_url", aiURL},
		{"ai_model", settings.AIModel},
		{"trusted_proxies", e.list(settings.TrustedProxies, "setup_no_names")},
	} {
		fmt.Fprintf(e.stdout, "  %-20s %s\n", line[0], line[1])
	}
	fmt.Fprintln(e.stdout)
	if settings.AIOn() {
		e.say("setup_show_ai_on", settings.AIAddress())
		e.aiElsewhere(settings)
	} else {
		e.say("setup_show_ai_off")
	}
	fmt.Fprintln(e.stdout)
	e.say("setup_show_language", e.text.Lang())
	return exitOK
}
