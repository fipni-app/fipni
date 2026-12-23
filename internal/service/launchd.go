//go:build unix

package service

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// This is launchd, the program that starts and watches the services of a Mac. It is
// built on every system of the same family, so that its tests run there too; only
// darwin.go uses it.

var (
	//go:embed fipni.plist
	macOwnText string
	//go:embed just-me.plist
	macJustMeText string
)

// launchd is the service on a Mac.
type launchd struct {
	*base
	leave time.Duration // how long a Fipni that is stopped may take to end
	retry time.Duration // how long to go on asking launchd to take the service
	root  bool          // the administrator runs this
	from  int64         // where in the file of messages the last start begins
}

func newLaunchd(at *base) *installer {
	find := at.account
	at.account = func(name string) (*user.User, error) {
		u, err := find(name)
		// One without a number: makeUser was stopped halfway, and gives it last.
		if err == nil && u != nil && u.Uid == noNumber {
			return nil, nil
		}
		return u, err
	}
	// Not next to the service file: launchd reads the folder that one is in, and it
	// is not written down that it leaves files with another ending alone.
	at.aside = filepath.Dir(at.Log)
	return &installer{at, &launchd{base: at, leave: 90 * time.Second, retry: 10 * time.Second, root: os.Geteuid() == 0}}
}

// noNumber is what a Mac says for a user that has no number: -2.
const noNumber = "4294967294"

// macOwn and macMine are the places of the two kinds.
func macOwn() Places {
	return Places{Own: true, Program: macProgram, File: macFile, Home: macHome, Data: macHome + "/.fipni", Log: macLog, Top: macTop, Commands: Commands{
		AsOwn:    macAsOwn,
		Messages: "sudo tail -n 50 " + macLog,
		TurnOn:   "sudo " + macProgram + " service install",
		Mend:     "sudo chown root:wheel " + macFile + " && sudo chmod 644 " + macFile,
		Delete:   "  sudo dscl . -delete /Users/" + Name + "\n  sudo dscl . -delete /Groups/" + Name + "\n  sudo rm -r " + macTop,
	}}
}

func macMine(home string) Places {
	const file = "~/Library/LaunchAgents/" + Label + ".plist"
	return Places{
		Program: filepath.Join(home, ".local", "bin", "fipni"),
		File:    filepath.Join(home, "Library", "LaunchAgents", Label+".plist"),
		Data:    filepath.Join(home, ".fipni"),
		Log:     filepath.Join(home, "Library", "Logs", "fipni.log"),
		Commands: Commands{
			Messages: "tail -n 50 ~/Library/Logs/fipni.log",
			TurnOn:   "~/.local/bin/fipni service install",
			Mend:     `sudo chown "$(id -un)" ` + file + " && chmod 644 " + file,
		},
	}
}

// domain is the part of launchd that the service is in: the computer's, or that of
// the person while they are logged in at the screen.
func (l *launchd) domain() string {
	if l.Own {
		return "system"
	}
	return "gui/" + strconv.Itoa(os.Getuid())
}

func (l *launchd) target() string { return l.domain() + "/" + Label }

func (l *launchd) text(lang string) string {
	in := func(text string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(text))
		return b.String()
	}
	text := macJustMeText
	blanks := []string{"@PROGRAM@", in(l.Program), "@DATA@", in(l.Data), "@LOG@", in(l.Log)}
	if l.Own {
		// The file has the real places in it, so that it can be read as it is. The
		// first of these begins like the third.
		text = macOwnText
		blanks = []string{macLog, in(l.Log), macHome + "/.fipni", in(l.Data), macProgram, in(l.Program)}
	}
	text = strings.Replace(text, "<string>en</string>", "<string>"+in(lang)+"</string>", 1)
	return strings.NewReplacer(blanks...).Replace(text)
}

// element is one piece of a service file as it is written, with what is in it.
type element struct {
	XMLName xml.Name
	Text    string    `xml:",chardata"`
	In      []element `xml:",any"`
}

// plist reads a service file of launchd's.
func plist(text string) (map[string]any, error) {
	d := xml.NewDecoder(strings.NewReader(text))
	var top element
	if err := d.Decode(&top); err != nil {
		return nil, err
	}
	for { // and nothing after it
		if t, err := d.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		} else if _, more := t.(xml.StartElement); more {
			return nil, errNotPlist
		}
	}
	if top.XMLName.Local != "plist" || len(top.In) != 1 {
		return nil, errNotPlist
	}
	value, err := top.In[0].value()
	if err != nil {
		return nil, err
	}
	dict, ok := value.(map[string]any)
	if !ok {
		return nil, errNotPlist
	}
	return dict, nil
}

var errNotPlist = i18n.Err("err_not_plist")

// value is what an element stands for: a string, true or false, a list, or names
// with their values. Numbers and the like stay as they are written. What launchd does
// not know is an error, as it is for launchd.
func (e element) value() (any, error) {
	kind := e.XMLName.Local
	if kind != "array" && kind != "dict" && len(e.In) != 0 {
		return nil, errNotPlist
	}
	switch kind {
	case "string":
		return e.Text, nil
	case "true", "false":
		return kind == "true", nil
	case "integer", "real", "date", "data":
		text := strings.TrimSpace(e.Text)
		if _, err := strconv.ParseInt(text, 10, 64); err != nil && kind == "integer" {
			return nil, errNotPlist
		}
		return [2]string{kind, text}, nil
	case "array":
		list := []any{}
		for _, in := range e.In {
			value, err := in.value()
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		return list, nil
	case "dict":
		dict := map[string]any{}
		for pair := range slices.Chunk(e.In, 2) {
			if len(pair) != 2 || pair[0].XMLName.Local != "key" || len(pair[0].In) != 0 {
				return nil, errNotPlist
			}
			name := pair[0].Text
			value, err := pair[1].value()
			if err != nil {
				return nil, err
			}
			// Of two with one name, launchd might take the other one.
			if _, twice := dict[name]; twice {
				return nil, errNotPlist
			}
			dict[name] = value
		}
		return dict, nil
	}
	return nil, errNotPlist
}

// check says why launchd would not take the service file. A Mac has no way to start
// a service again with the file it had read before: the old one goes, and then the
// file is read. So a mistake in it would leave no Fipni at all.
func (l *launchd) check() error {
	info, err := os.Lstat(l.File)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return i18n.Err("err_not_ordinary_file", l.File)
	}
	// launchd refuses one that others may change or that is marked as a program, and for
	// the whole computer one that is not the administrator's in its group too.
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !mineAlone(info) || info.Mode().Perm()&0o111 != 0 || l.Own && l.root && st.Gid != 0 {
		return i18n.Err("err_service_file_open", l.File, l.Mend)
	}
	text, err := os.ReadFile(l.File)
	if err != nil {
		return err
	}
	file, err := plist(string(text))
	if err != nil {
		return i18n.Err("err_service_file_wrong", l.File, err)
	}
	if file["Label"] != Label {
		return i18n.Err("err_service_file_label", l.File, Label)
	}
	return nil
}

// variables are those that a service file sets for Fipni.
func variables(file map[string]any) map[string]any {
	set, _ := file["EnvironmentVariables"].(map[string]any)
	return set
}

func (l *launchd) named(text string) string {
	file, _ := plist(text)
	data, _ := variables(file)["FIPNI_DATA"].(string)
	return data
}

func (l *launchd) folder(text string) string {
	file, _ := plist(text)
	// Another command may choose another folder, whatever the variable says.
	program, other := file["Program"]
	if other && program != l.Program || !reflect.DeepEqual(file["ProgramArguments"], []any{l.Program, "serve"}) {
		return ""
	}
	// Another user keeps its data where Fipni's own does not.
	if l.Own && file["UserName"] != Name {
		return ""
	}
	return fromTop(l.named(text))
}

func (l *launchd) changed(text string) bool {
	theirs, err := plist(text)
	if err != nil {
		return true
	}
	mine, _ := plist(l.text("en"))
	for _, file := range []map[string]any{theirs, mine} {
		// What was chosen when the file was written is not a change of the person's.
		delete(variables(file), "FIPNI_LANG")
		if !l.Own {
			delete(variables(file), "FIPNI_DATA")
		}
	}
	return !reflect.DeepEqual(theirs, mine)
}

// off says whether the service was turned off, with "launchctl disable". launchd
// keeps that in a list of its own, which counts for more than the service file.
func (l *launchd) off(ctx context.Context) (bool, error) {
	out, err := l.run(ctx, "launchctl", "print-disabled", l.domain())
	if err != nil {
		return false, err
	}
	for line := range strings.Lines(out) {
		name, is, _ := strings.Cut(strings.TrimSpace(line), " => ")
		if name == `"`+Label+`"` {
			return is == "disabled" || is == "true", nil // the second on an older Mac
		}
	}
	text, _ := os.ReadFile(l.File)
	file, _ := plist(string(text))
	return file["Disabled"] == true, nil
}

// job asks launchd whether it has the service, as which process Fipni runs, and for
// its word on how the service is. The answer is meant for people, and Apple says that
// its form may change. So only this much is read from it, and it is never enough to
// say that Fipni runs: see up.
func (l *launchd) job(ctx context.Context) (there bool, pid int, is string, err error) {
	out, err := l.run(ctx, "launchctl", "print", l.target())
	if ctx.Err() != nil {
		return false, 0, "", ctx.Err() // nobody was asked: that is not a "no"
	}
	if err != nil {
		return false, 0, "", nil
	}
	// Only the service's own lines count: the blocks inside it are about other things,
	// which have a state and a process too. Its own lines are set in as far as the first
	// of them, and those of a block further. The braces around a block do not tell: a
	// folder or a variable that is shown in one may have a brace in its name.
	own, margin := map[string]string{}, ""
	for line := range strings.Lines(out) {
		text := strings.TrimLeft(line, " \t")
		in := line[:len(line)-len(text)]
		if margin == "" {
			margin = in
		}
		if name, value, ok := strings.Cut(strings.TrimSpace(text), " = "); ok && in != "" && in == margin {
			own[name] = value
		}
	}
	pid, _ = strconv.Atoi(own["pid"])
	return true, pid, own["state"], nil
}

func (l *launchd) ask(ctx context.Context) (State, error) {
	if !l.Own {
		// A person's part of launchd is there only while they are logged in. Without it
		// every other answer would be a "no" that means nothing.
		if _, err := l.run(ctx, "launchctl", "print", l.domain()); ctx.Err() != nil {
			return State{}, ctx.Err()
		} else if err != nil {
			return State{}, i18n.Err("err_service_no_login", err)
		}
	}
	off, err := l.off(ctx)
	if err != nil {
		return State{}, err
	}
	loaded, pid, is, err := l.job(ctx)
	if err != nil {
		return State{}, err
	}
	_, err = os.Lstat(l.File)
	state := State{Installed: loaded || err == nil, Is: Stopped, Starts: Never, pid: pid}
	if pid != 0 {
		state.Is = Running
		state.Since = l.since(ctx, pid)
	} else if strings.HasPrefix(is, "spawn") { // "spawn scheduled"
		state.Is = Retrying
	}
	if err == nil && !off {
		state.Starts = AtLogin
		if l.Own {
			state.Starts = WithComputer
		}
	}
	return state, nil
}

// since asks when a process was started.
func (l *launchd) since(ctx context.Context, pid int) time.Time {
	out, err := l.run(ctx, "ps", "-o", "etime=", "-p", strconv.Itoa(pid))
	if ran, ok := elapsed(out); ok && err == nil {
		return time.Now().Add(-ran)
	}
	return time.Time{}
}

// elapsed reads for how long a process has run, as ps writes it: "04:05" is minutes
// and seconds, and "2-03:04:05" has days and hours before them. Unlike the time of the
// start, it does not depend on a time zone.
func elapsed(text string) (time.Duration, bool) {
	days, rest, long := strings.Cut(strings.TrimSpace(text), "-")
	if !long {
		days, rest = "0", days
	}
	parts := strings.Split(rest, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	total, err := strconv.Atoi(days)
	if err != nil {
		return 0, false
	}
	if len(parts) == 2 {
		parts = slices.Insert(parts, 0, "0")
	}
	for i, most := range []int{24, 60, 60} {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return 0, false
		}
		total = total*most + n
	}
	return time.Duration(total) * time.Second, true
}

// makeUser makes the user and its group. A Mac has no single command for a user
// that is no person: the one there is wants a name that begins with "_". Each step
// can be done again. The number comes last, because without one the user does not
// count as made.
func (l *launchd) makeUser(ctx context.Context) error {
	users, err := l.numbers(ctx, "/Users", "UniqueID")
	if err != nil {
		return err
	}
	groups, err := l.numbers(ctx, "/Groups", "PrimaryGroupID")
	if err != nil {
		return err
	}
	// Below 500 a user is not shown where people log in. Apple gives its own numbers
	// from 200 on, more with every version, so this begins at the other end.
	id := 0
	for n := 499; n >= 400 && id == 0; n-- {
		if !slices.Contains(mapped(users), n) && !slices.Contains(mapped(groups), n) {
			id = n
		}
	}
	if id == 0 {
		return i18n.Err("err_service_no_number")
	}
	group, there := groups[Name] // from a time before, or somebody's: its number stays
	var steps [][]string
	if !there {
		group = id
		steps = [][]string{{"/Groups/" + Name}, {"/Groups/" + Name, "PrimaryGroupID", strconv.Itoa(group)}}
	}
	person := "/Users/" + Name
	steps = append(steps, []string{person},
		[]string{person, "RealName", "Fipni"},
		[]string{person, "Password", "*"}, // no password fits
		[]string{person, "UserShell", "/usr/bin/false"},
		[]string{person, "IsHidden", "1"},
		[]string{person, "NFSHomeDirectory", l.Home},
		[]string{person, "PrimaryGroupID", strconv.Itoa(group)},
		[]string{person, "UniqueID", strconv.Itoa(id)})
	for _, step := range steps {
		// Others who make users this way found that it fails now and then for no
		// reason, and works the next time.
		var err error
		for range 3 {
			if _, err = l.run(ctx, "dscl", append([]string{".", "-create"}, step...)...); err == nil {
				break
			}
			wait(ctx, l.look)
		}
		if err != nil {
			return err
		}
	}
	// launchd looks the user up too. Until that works, it could not start Fipni.
	for end := time.Now().Add(l.retry); ; wait(ctx, l.look) {
		if u, err := l.account(Name); err != nil {
			return err
		} else if u != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(end) {
			return i18n.Err("err_service_no_user", Name)
		}
	}
}

// numbers lists the users or the groups of this Mac with their numbers.
func (l *launchd) numbers(ctx context.Context, kind, number string) (map[string]int, error) {
	out, err := l.run(ctx, "dscl", ".", "-list", kind, number)
	if err != nil {
		return nil, err
	}
	all := map[string]int{}
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) == 2 {
			if n, err := strconv.Atoi(f[1]); err == nil {
				all[f[0]] = n
			}
		}
	}
	return all, nil
}

func mapped(all map[string]int) []int {
	var numbers []int
	for _, n := range all {
		numbers = append(numbers, n)
	}
	return numbers
}

// wait lets time pass, unless there is no time left.
func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// enable has nothing to do for a service that was not turned off: launchd starts what
// is in its folder.
func (l *launchd) enable(ctx context.Context) error {
	off, err := l.off(ctx)
	if err != nil || !off {
		return err
	}
	_, err = l.run(ctx, "launchctl", "enable", l.target())
	return err
}

func (l *launchd) start(ctx context.Context) error {
	// launchd starts nothing that was turned off, and says so when Fipni is already
	// stopped.
	if off, err := l.off(ctx); err != nil {
		return err
	} else if off {
		return i18n.Err("err_service_turned_off", l.TurnOn)
	}
	if err := l.makeLog(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Between these two there is no Fipni, and Ctrl+C must not leave it so.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*(l.leave+l.retry))
	defer cancel()
	if err := l.stop(ctx); err != nil {
		return err
	}
	for end := time.Now().Add(l.retry); ; wait(ctx, l.look) {
		_, err := l.run(ctx, "launchctl", "bootstrap", l.domain(), l.File)
		if err == nil {
			return nil
		}
		// Right after a service has gone, launchd may still refuse the next one. It
		// also calls it an error when the service is there already.
		if there, _, _, _ := l.job(ctx); there {
			return nil
		}
		if ctx.Err() != nil || time.Now().After(end) {
			return err
		}
	}
}

// stop has launchd drop the service, which stops Fipni, and waits until it is gone.
// launchd gives it as long as the service file says, and may answer before that, with
// an error that only means "not yet". So what counts is whether it is still there.
func (l *launchd) stop(ctx context.Context) error {
	there, pid, _, err := l.job(ctx)
	if err != nil || !there {
		return err
	}
	_, said := l.run(ctx, "launchctl", "bootout", l.target())
	for end := time.Now().Add(l.leave); there; wait(ctx, l.look) {
		if time.Now().After(end) {
			return cmp.Or(said, i18n.Err("err_service_still_running", pid))
		}
		if there, pid, _, err = l.job(ctx); err != nil {
			return err
		}
	}
	return nil
}

// forget has nothing to do: launchd dropped the service when it was stopped.
func (l *launchd) forget(context.Context) error { return nil }

// makeLog makes the file for Fipni's messages, which only its user can read, and
// remembers how far it goes. launchd could make it too, but not for Fipni's own user:
// the folder is the administrator's.
func (l *launchd) makeLog() error {
	if err := os.MkdirAll(filepath.Dir(l.Log), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.Log, os.O_WRONLY|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENXIO) { // a link, a pipe
		return i18n.Err("err_not_ordinary_file", l.Log)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return i18n.Err("err_not_ordinary_file", l.Log)
	}
	l.from = info.Size()
	if l.Own {
		u, err := l.account(Name)
		if err != nil {
			return err
		}
		if u == nil {
			return i18n.Err("err_service_no_user", Name)
		}
		uid, _ := strconv.Atoi(u.Uid)
		gid, _ := strconv.Atoi(u.Gid)
		if err := f.Chown(uid, gid); err != nil {
			return err
		}
	}
	return f.Chmod(0o600)
}

// Messages are the last lines that came into the file since Fipni was last started
// from here.
func (l *launchd) Messages(context.Context, time.Time) []string {
	f, err := os.OpenFile(l.Log, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	from := l.from
	if from > info.Size() { // Fipni has emptied it since
		from = 0
	}
	const most = 64 << 10
	text, err := io.ReadAll(io.NewSectionReader(f, max(from, info.Size()-most), most))
	if err != nil {
		return nil
	}
	lines := slices.DeleteFunc(strings.Split(string(text), "\n"), func(line string) bool { return strings.TrimSpace(line) == "" })
	return lines[max(0, len(lines)-15):]
}

// runner starts a program of the system, as computer.run does.
type runner func(ctx context.Context, name string, args ...string) (string, error)

// lsof is the Mac's program that lists what a process has open: the addresses it
// takes connections at, and the files it was started from. It can wait for ever for a
// drive on the network that is gone.
func lsof(run runner, pid int, what ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return run(ctx, "lsof", append([]string{"-nP", "-a", "-p", strconv.Itoa(pid)}, what...)...)
}

func lsofListens(run runner, pid int) ([]string, error) {
	out, err := lsof(run, pid, "-iTCP", "-sTCP:LISTEN", "-Ftn")
	if at := lsofAddresses(out); len(at) > 0 {
		return at, nil
	}
	return nil, err // it calls it an error when there are none
}

// lsofAddresses reads lines such as "tIPv4" and "n127.0.0.1:8765". It writes "*" for
// every address of a kind.
func lsofAddresses(out string) []string {
	var at []string
	kind := ""
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if is, ok := strings.CutPrefix(line, "t"); ok {
			kind = is
		} else if name, ok := strings.CutPrefix(line, "n"); ok {
			if port, every := strings.CutPrefix(name, "*:"); every && kind == "IPv6" {
				name = "[::]:" + port
			} else if every {
				name = "0.0.0.0:" + port
			}
			at = append(at, name)
		}
	}
	return at
}

// lsofRuns says whether a process was started from this very file. A file goes by its
// drive and its number there: a newer one in the same place has another number, and one
// on another drive may have the same.
func lsofRuns(run runner, pid int, file fs.FileInfo) bool {
	st, ok := file.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	out, _ := lsof(run, pid, "-d", "txt", "-FDi")
	return lsofHas(out, uint32(st.Dev), uint64(st.Ino))
}

// lsofHas looks for a file in lines such as "D0x1000004" and "i8472613", the drive and
// the number of each file, in this order.
func lsofHas(out string, drive uint32, number uint64) bool {
	at, is := "D0x"+strconv.FormatUint(uint64(drive), 16), "i"+strconv.FormatUint(number, 10)
	last := "" // the drive of the file that these lines are about
	for _, line := range strings.Fields(out) {
		switch line[0] {
		case 'D':
			last = line
		case 'i':
			if last == at && line == is {
				return true
			}
			last = ""
		}
	}
	return false
}
