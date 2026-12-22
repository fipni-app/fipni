package web

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/settings"
	"github.com/fipni-app/fipni/internal/store"
)

// The Settings page, and where its forms go: those take only a POST.
const (
	settingsPath         = Prefix + "settings"
	settingsSavePath     = settingsPath + "/save"
	settingsPasswordPath = settingsPath + "/password"
	backupNowPath        = settingsPath + "/backup"
	downloadPath         = settingsPath + "/download"
	testAIPath           = settingsPath + "/test-ai"
)

// maxSettingsBytes is the most a form of the Settings page may send: a long
// list of proxies fits.
const maxSettingsBytes = 16 << 10

// settingsDone are the things the page can say it has just done; anything else
// in the address says nothing.
var settingsDone = []string{"saved", "reset", "same", "password", "backup", "backup_problems"}

type settingsData struct {
	Problem  string // what went wrong, in a sentence, or ""
	Good     string // what went well, in a sentence, or ""
	FileBad  string // the mistake in config.json, or ""
	Sections []settingsSection
	Confirm  confirmState
	WebName  string       // the web page's name, or what the person had typed as the new one
	Backups  *backupsData // nil if this page does not do backups
	AIOn     bool
	// AIElsewhere is the AI helper's address when that is not this computer.
	AIElsewhere string
}

type backupsData struct {
	Latest *backup.Info // nil if there is none
	Error  string       // why the backup folder could not be looked at, or ""
}

type settingsSection struct {
	Name     string
	Settings []settingRow
	Password bool // a change here asks for the web password
	Editable bool
}

type settingRow struct {
	settings.Setting
	Typed string // what the form holds: the value, or what the person had typed
	// Elsewhere: the person changed this on a page that showed an older value,
	// so saving what they typed would put it in place of a newer one.
	Elsewhere bool
}

// confirmState is how the person can confirm a change that asks for the web
// password.
type confirmState struct {
	Name        string // the web page's name, if a password is set
	PasswordSet bool
	LinkUntil   time.Time // with no password set: until when this browser's one-time link counts
}

func (h *handler) confirmState(session string) (confirmState, error) {
	name, set, err := h.core.WebAdminName()
	if err != nil || set {
		return confirmState{Name: name, PasswordSet: set}, err
	}
	until, fresh, err := h.core.WebFreshLink(session)
	if err != nil || !fresh {
		return confirmState{}, err
	}
	return confirmState{LinkUntil: until}, nil
}

// confirm checks the web password that came with a change, under the login
// page's lockout: both count wrong tries together, so this is no second place to
// guess at. It needs no limit a minute besides, as the login page does for names
// that do not exist: here the name is always the real one, and its lockout comes
// sooner. While no password is set, a browser that a one-time link has just let
// in needs none. It returns "" if the person is confirmed, with the proof of it,
// which the change looks at again; otherwise the message to show, with its status.
func (h *handler) confirm(w http.ResponseWriter, r *http.Request, session string) (proof store.WebProof, status int, problem string, err error) {
	name, set, err := h.core.WebAdminName()
	if err != nil {
		return proof, 0, "", err
	}
	if !set {
		_, fresh, err := h.core.WebFreshLink(session)
		if err != nil || fresh {
			return h.core.WebLinkProof(session), 0, "", err
		}
		return proof, http.StatusForbidden, "web_confirm_none_set", nil
	}
	password := r.PostForm.Get("password")
	if password == "" {
		return proof, http.StatusForbidden, "web_confirm_missing", nil
	}
	client := h.client(r)
	from := limiterKey(clientAddress(r, h.core.TrustedProxies()))
	if !h.lockout.Try(from, name) {
		if err := h.core.WebConfirmLocked(client); err != nil {
			h.log.Error("could not record a refused password", "error", err)
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(lockFor/time.Second)))
		return proof, http.StatusTooManyRequests, "web_confirm_locked", nil
	}
	proof, err = h.core.WebConfirm(password, client)
	if errors.Is(err, store.ErrBadLogin) {
		return proof, http.StatusForbidden, "web_confirm_wrong", nil
	}
	if err != nil {
		return proof, 0, "", err
	}
	h.lockout.Clear(from, name)
	return proof, 0, "", nil
}

// stillHolds asks whether a proof still holds, for what can only ask just before
// it acts.
func (h *handler) stillHolds(proof store.WebProof) func() error {
	return func() error { return h.core.WebProofHolds(proof) }
}

// webNameField is the web page's new name among what the person had typed.
const webNameField = "web_name"

// said is what the Settings page says after something was done or refused there.
type said struct {
	status        int // 0 is 200 OK
	problem, good string
	// typed holds what the person had changed when a change was refused, so that
	// nothing has to be typed again; never a password. What they had not changed
	// is not in it: the page then shows that as it is now, or saving again would
	// put back an older value. was holds what the page had shown them for it.
	typed, was map[string]string
}

// showSettings shows the Settings page.
func (h *handler) showSettings(w http.ResponseWriter, r *http.Request, session string, say said) {
	all, fileProblem := h.manager.List()
	data := settingsData{Problem: say.problem, Good: say.good}
	if fileProblem != nil {
		data.FileBad = h.plain(fileProblem)
	}
	if done := r.URL.Query().Get("done"); slices.Contains(settingsDone, done) {
		data.Good = cmp.Or(data.Good, h.text.T("web_settings_done_"+done))
	} else if done == "unsynced" {
		data.Problem = cmp.Or(data.Problem, h.text.T("web_settings_unsynced"))
	}
	var err error
	if data.Confirm, err = h.confirmState(session); err != nil {
		h.failed(w, r, err)
		return
	}
	if h.manager.Backups != nil {
		data.Backups = &backupsData{}
		if latest, found, err := h.manager.LatestBackup(); err != nil {
			data.Backups.Error = h.text.Error(err)
		} else if found {
			data.Backups.Latest = &latest
		}
	}
	data.WebName = data.Confirm.Name
	if name, ok := say.typed[webNameField]; ok {
		data.WebName = name
	}
	data.AIOn = h.core.Settings().AIOn()
	if c := h.core.Settings(); c.AIOn() && !c.AIHere() {
		data.AIElsewhere = c.AIAddress()
	}
	for _, s := range all {
		row := settingRow{Setting: s, Typed: s.Value}
		if text, ok := say.typed[s.Name]; ok {
			row.Typed = text
			row.Elsewhere = say.was[s.Name] != s.Value && text != s.Value
		}
		last := len(data.Sections) - 1
		if last < 0 || data.Sections[last].Name != s.Section {
			data.Sections = append(data.Sections, settingsSection{Name: s.Section})
			last++
		}
		section := &data.Sections[last]
		section.Settings = append(section.Settings, row)
		section.Password = section.Password || s.Password
		section.Editable = section.Editable || !s.ReadOnly
	}
	h.show(w, r, cmp.Or(say.status, http.StatusOK), "settings", h.text.T("web_settings_title"), true, data)
}

// plain is an error in the person's language, without the name of the file the
// settings are in: here the person fills in a form.
func (h *handler) plain(err error) string {
	return strings.TrimPrefix(h.text.Error(err), "config.json: ")
}

// unchanged says why nothing was changed.
func (h *handler) unchanged(why string) string { return h.text.T("web_settings_problem", why) }

func (h *handler) settingsPage(w http.ResponseWriter, r *http.Request) {
	session, _, err := h.session(r)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	h.showSettings(w, r, session, said{status: http.StatusOK, problem: ""})
}

// saveSettings changes the settings of one part of the page, or puts one of
// them back to its default. Only what the person changed on the page is
// changed: the form also carries the values it was shown with, so a page left
// open since yesterday does not undo what was changed since.
func (h *handler) saveSettings(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	if !h.changeAllowedUpTo(w, r, session, owner, "web_settings_refused", maxSettingsBytes) {
		return
	}
	var changes []settings.Change
	reset := r.PostForm.Get("reset")
	typed, was := map[string]string{}, map[string]string{}
	for _, f := range settings.Fields {
		if !r.PostForm.Has(f.Name) || f.Name == reset {
			continue
		}
		value, shown := strings.TrimSpace(r.PostForm.Get(f.Name)), r.PostForm.Get("was_"+f.Name)
		if value != shown {
			typed[f.Name], was[f.Name] = value, shown
			changes = append(changes, settings.Change{Name: f.Name, Value: value})
		}
	}
	done := "saved"
	if reset != "" {
		// The Reset button changes that one setting, nothing else in its form.
		changes = []settings.Change{{Name: reset, Reset: true}}
		done = "reset"
	}
	again := func(status int, why string) {
		h.showSettings(w, r, session, said{status: status, problem: h.unchanged(why), typed: typed, was: was})
	}
	if len(changes) == 0 {
		http.Redirect(w, r, settingsPath+"?done=same", http.StatusSeeOther)
		return
	}
	// Looked at before the password is: a mistake in a value costs no try.
	if err := h.manager.Check(changes); err != nil {
		again(http.StatusBadRequest, h.plain(err))
		return
	}
	var confirmed func() error
	if settings.NeedsPassword(changes) {
		proof, status, problem, err := h.confirm(w, r, session)
		if err != nil {
			h.failed(w, r, err)
			return
		}
		if problem != "" {
			again(status, h.text.T(problem))
			return
		}
		confirmed = h.stillHolds(proof)
	}
	changed, err := h.manager.Change(changes, confirmed)
	if errors.Is(err, store.ErrWebSessionOver) {
		h.failed(w, r, err)
		return
	}
	if errors.Is(err, config.ErrUnsynced) {
		h.log.Error("the settings are saved, but the disk did not confirm it", "error", err)
		http.Redirect(w, r, settingsPath+"?done=unsynced", http.StatusSeeOther)
		return
	}
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, settings.ErrNotSaved) {
			h.log.Error("could not save the settings", "error", err)
			status = http.StatusInternalServerError
		}
		again(status, h.plain(err))
		return
	}
	if len(changed) == 0 && done == "saved" {
		done = "same"
	}
	http.Redirect(w, r, settingsPath+"?done="+done, http.StatusSeeOther)
}

// changePassword sets or changes the web page's name and password, for a person
// who gives the one there is. This browser stays logged in, with a new session.
func (h *handler) changePassword(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	if !h.changeAllowedUpTo(w, r, session, owner, "web_settings_refused", maxSettingsBytes) {
		return
	}
	name, password := r.PostForm.Get(webNameField), r.PostForm.Get("new")
	again := func(status int, problem string) {
		h.showSettings(w, r, session, said{status: status, problem: h.unchanged(problem), typed: map[string]string{webNameField: name}})
	}
	if password != r.PostForm.Get("again") {
		again(http.StatusBadRequest, h.text.T("web_setup_mismatch"))
		return
	}
	if err := core.CheckWebChange(name, password); err != nil {
		again(http.StatusBadRequest, h.text.Error(err))
		return
	}
	proof, status, problem, err := h.confirm(w, r, session)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	if problem != "" {
		again(status, h.text.T(problem))
		return
	}
	fresh, expires, err := h.core.WebChangePassword(name, password, proof, h.client(r))
	if err != nil {
		h.failed(w, r, err)
		return
	}
	h.setSession(w, r, fresh, expires)
	http.Redirect(w, r, settingsPath+"?done=password", http.StatusSeeOther)
}

// testAI asks the model's server one question, as a search would, and says how it
// went. It uses the saved address, never one from the request, and sends a fixed
// sentence, no page's text.
func (h *handler) testAI(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	if !h.changeAllowed(w, r, session, owner, "web_settings_refused") {
		return
	}
	h.allowTime(w, settings.TestAILimit+time.Minute)
	result, err := h.manager.TestAI(r.Context())
	if err != nil {
		h.showSettings(w, r, session, said{problem: h.text.T("web_ai_test_failed", h.text.Error(err))})
		return
	}
	h.showSettings(w, r, session, said{good: h.text.T("web_ai_test_worked", result.Model, result.Address, result.Took.Milliseconds())})
}

// settingValue shows a value as the page says it: a choice in words, and an
// empty one as "empty".
func settingValue(text i18n.Printer) func(f settings.Field, value string) string {
	return func(f settings.Field, value string) string {
		switch {
		case value == "":
			return text.T("web_settings_empty")
		case f.Kind == settings.Choice:
			return text.T("setting_" + f.Name + "_" + value)
		case f.Kind == settings.YesNo && value == "yes":
			return text.T("web_yes")
		case f.Kind == settings.YesNo:
			return text.T("web_no")
		}
		return value
	}
}
