package tray

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/service"
	"github.com/fipni-app/fipni/internal/whocan"
	"github.com/fipni-app/fipni/logo"
)

// desk is a stand-in for a computer.
type desk struct {
	mu      sync.Mutex
	there   []program
	says    string // what "service status --json" prints
	askErr  error
	doErr   error
	takes   time.Duration // to turn Fipni on or off
	slow    time.Duration // to say how Fipni is
	did     []string
	asked   int
	entry   bool
	setErr  error
	openErr error
	others  string // what others than the administrator can change
	howErr  error  // why that cannot be told
}

// set changes the stand-in while the tray runs.
func (d *desk) set(change func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change()
}

func (d *desk) programs() []program { return d.there }

func (d *desk) ask(ctx context.Context, _ program, args ...string) ([]byte, error) {
	d.mu.Lock()
	d.asked++
	says, err, slow := d.says, d.askErr, d.slow // as it is when it is asked
	d.mu.Unlock()
	if got := strings.Join(args, " "); got != "service status --json" {
		return nil, fmt.Errorf("asked with %q", got)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(slow):
	}
	return []byte(says), err
}

func (d *desk) do(p program, args ...string) error {
	time.Sleep(d.takes)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.did = append(d.did, fmt.Sprint(p.own, " ", strings.Join(args, " ")))
	if d.doErr == nil {
		d.says = saying(p.own, map[string]string{"restart": isRunning, "stop": isStopped}[args[1]])
	}
	return d.doErr
}

func (d *desk) open(address string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.did = append(d.did, "open "+address)
	return d.openErr
}

func (d *desk) openApp(address string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.did = append(d.did, "openApp "+address)
	return d.openErr
}

func (d *desk) starts() bool { return d.entry }
func (d *desk) renew() error { return nil }
func (d *desk) setStarts(on bool) error {
	if d.setErr == nil {
		d.entry = on
	}
	return d.setErr
}

var (
	own  = program{"/own/fipni", true}
	mine = program{"/mine/fipni", false}
)

// saying is what the installed program prints for one service.
func saying(own bool, is string) string {
	s := fmt.Sprintf(`{"own":%v,"is":%q,"starts":"with_computer"`, own, is)
	if is == isRunning {
		s += `,"since":"2026-12-22T17:20:00Z","listens":["0.0.0.0:8766","127.0.0.1:9999"]`
	}
	return "[" + s + "}]"
}

func none(context.Context) bool { return false }
func some(context.Context) bool { return true }

func TestTheWordsAreThoseOfTheService(t *testing.T) {
	for ours, theirs := range map[string]string{isRunning: service.Running, isStarting: service.Starting,
		isRetrying: service.Retrying, isFailed: service.Failed, isStopped: service.Stopped} {
		if ours != theirs || !known(ours) {
			t.Errorf("%q here, %q there", ours, theirs)
		}
	}
	for _, is := range []string{"", byHand, notThere, notKnown, "another"} {
		if known(is) {
			t.Errorf("%q counts as a word of the service", is)
		}
	}
}

func TestLook(t *testing.T) {
	both := []program{own, mine}
	for what, c := range map[string]struct {
		there   []program
		says    string
		err     error
		answers bool
		is      string
		program program
		web     string
	}{
		"it runs":                    {both, saying(true, isRunning), nil, false, isRunning, own, "http://127.0.0.1:9999/web/"},
		"for one person":             {both, saying(false, isRunning), nil, false, isRunning, mine, "http://127.0.0.1:9999/web/"},
		"it is off":                  {both, saying(true, isStopped), nil, false, isStopped, own, ""},
		"it failed":                  {both, saying(true, isFailed), nil, true, isFailed, own, ""},
		"off, and something answers": {both, saying(true, isStopped), nil, true, byHand, program{}, ""},
		"by hand":                    {nil, "", nil, true, byHand, program{}, "http://127.0.0.1:8765/web/"},
		"by hand, with a program":    {both, "[]", nil, true, byHand, program{}, "http://127.0.0.1:8765/web/"},
		"nothing":                    {nil, "", nil, false, notThere, program{}, ""},
		"only a program":             {both, "[]", nil, false, notThere, program{}, ""},
		"an older program":           {both, "Usage: fipni", errors.New("exit 2"), false, notKnown, own, ""},
		"no JSON":                    {both, "Fipni runs", nil, false, notKnown, own, ""},
		"an error, and it answers":   {both, "", errors.New("exit 1"), true, byHand, program{}, "http://127.0.0.1:8765/web/"},
		"a word from later":          {both, saying(true, "resting"), nil, false, notThere, program{}, ""},
		"its program is elsewhere":   {[]program{mine}, saying(true, isRunning), nil, false, byHand, program{}, "http://127.0.0.1:9999/web/"},
		"and that one does not run":  {[]program{mine}, saying(true, isStopped), nil, false, notThere, program{}, ""},
		"the system names no place":  {both, `[{"own":true,"is":"running"}]`, nil, true, isRunning, own, "http://127.0.0.1:8765/web/"},
		"and nothing answers either": {both, `[{"own":true,"is":"running"}]`, nil, false, isRunning, own, ""},
		"only for other computers":   {both, `[{"own":true,"is":"running","listens":["0.0.0.0:8766"]}]`, nil, true, isRunning, own, ""},
		"two, and the second runs": {both, "[" + strings.Trim(saying(true, isFailed), "[]") + "," + saying(false, isRunning)[1:], nil, false,
			isRunning, mine, "http://127.0.0.1:9999/web/"},
		"two, and the first has no program": {[]program{mine}, "[" + strings.Trim(saying(true, isStopped), "[]") + "," + saying(false, isStopped)[1:], nil, false,
			isStopped, mine, ""},
		"that one runs": {[]program{mine}, "[" + strings.Trim(saying(true, isRunning), "[]") + "," + saying(false, isStopped)[1:], nil, false,
			byHand, program{}, "http://127.0.0.1:9999/web/"},
	} {
		asks := none
		if c.answers {
			asks = some
		}
		got := look(t.Context(), &desk{there: c.there, says: c.says, askErr: c.err}, asks)
		if got.state.Is != c.is || got.program != c.program || got.web != c.web {
			t.Errorf("%s: %q with %+v at %q, want %q with %+v at %q", what, got.state.Is, got.program, got.web, c.is, c.program, c.web)
		}
	}
}

// Only an address that this computer alone reaches is opened: whatever the program prints.
func TestPage(t *testing.T) {
	for listens, want := range map[string]string{
		"127.0.0.1:8765":     "http://127.0.0.1:8765/web/",
		"[::1]:80":           "http://[::1]:80/web/",
		"0.0.0.0:8765":       "",
		"192.0.2.7:8765":     "",
		"localhost:8765":     "",
		"[::1%25x]:80":       "",
		"127.0.0.1":          "",
		"127.0.0.1:1/../x":   "",
		"file:///etc/passwd": "",
		"":                   "",
	} {
		if got := page(listens); got != want {
			t.Errorf("%q: %q, want %q", listens, got, want)
		}
	}
}

func TestAnswers(t *testing.T) {
	const fipni = `{"error":{"code":"unauthorized","message":"No."}}`
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("it was led to another address")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, fipni)
	}))
	defer elsewhere.Close()
	reply := func(status int, text string) bool {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Method != http.MethodGet || r.URL.Path != "/api/v1/agents" {
				t.Errorf("%s %s with %q", r.Method, r.URL, r.Header)
			}
			if status == http.StatusFound {
				w.Header().Set("Location", elsewhere.URL)
			}
			w.WriteHeader(status)
			fmt.Fprint(w, text)
		}))
		defer s.Close()
		return answersAt(t.Context(), s.URL)
	}
	if !reply(401, fipni) {
		t.Error("a Fipni is not recognized")
	}
	if reply(200, fipni) || reply(401, `{"error":"unauthorized"}`) || reply(401, `{"error":{"code":"no_key"}}`) || reply(401, "") || reply(302, fipni) {
		t.Error("another program is taken for Fipni")
	}
	if answersAt(t.Context(), "http://127.0.0.1:1") {
		t.Error("nothing is there, and it answers")
	}
}

// shown runs the tray against a stand-in, and gives what it shows after each step.
func shown(t *testing.T, d *desk, asks func(context.Context) bool, steps func(at func() view, clicks chan<- click)) {
	t.Helper()
	was := changeable
	defer func() { changeable = was }()
	changeable = func(string) (string, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.others, d.howErr
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		clicks := make(chan click)
		var mu sync.Mutex
		var last view
		a := &app{desk: d, text: i18n.New("en"), answers: asks,
			now: func() time.Time { return time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC) }}
		over := make(chan bool)
		go func() {
			a.run(ctx, clicks, func(v view) {
				mu.Lock()
				defer mu.Unlock()
				last = v
			})
			close(over)
		}()
		steps(func() view {
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			return last
		}, clicks)
		end()
		<-over
	})
}

func TestOnAndOff(t *testing.T) {
	for _, p := range []program{own, mine} {
		d := &desk{there: []program{own, mine}, says: saying(p.own, isRunning), takes: 25 * time.Second}
		more := ""
		if !p.own {
			more = " --just-me"
		}
		shown(t, d, none, func(at func() view, clicks chan<- click) {
			on := view{icon: logo.On, line: "Fipni is running, since 17:20", web: "http://127.0.0.1:9999/web/", turn: turnOff}
			if v := at(); v != on {
				t.Fatalf("it runs: %+v", v)
			}
			clicks <- clickTurn
			if v := at(); !v.busy || v.line != "Turning Fipni off…" || v.web != "" {
				t.Errorf("while it is turned off: %+v", v)
			}
			var asked, since int
			d.set(func() { asked = d.asked })
			clicks <- clickTurn // once is enough
			clicks <- opened
			time.Sleep(12 * time.Second)
			at()
			d.set(func() { since = d.asked - asked })
			if since > 0 {
				t.Error("Fipni is asked how it is while it is being turned off")
			}
			time.Sleep(14 * time.Second)
			off := view{icon: logo.Off, line: "Fipni is off", turn: turnOn}
			if v := at(); v != off {
				t.Errorf("it is off: %+v", v)
			}
			clicks <- clickTurn
			time.Sleep(26 * time.Second)
			if v := at(); v != on {
				t.Errorf("it runs again: %+v", v)
			}
			want := fmt.Sprintf("[%[1]v service stop%[2]s %[1]v service restart%[2]s]", p.own, more)
			if got := fmt.Sprint(d.did); got != want {
				t.Errorf("it did %s, want %s", got, want)
			}
		})
	}
}

// How Fipni is changes without a click too.
func TestWhatIsShownFollowsFipni(t *testing.T) {
	d := &desk{there: []program{own}, says: saying(true, isRunning)}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		at()
		for says, want := range map[string]view{
			saying(true, isStarting): {icon: logo.Off, line: "Fipni is starting", turn: turnOff},
			saying(true, isRetrying): {icon: logo.Stopped, line: "Fipni stopped by itself, with an error", turn: turnOn, note: "To see why, type in a terminal: " + typed(own, false, "service status")},
			saying(true, isFailed):   {icon: logo.Stopped, line: "Fipni stopped by itself, with an error", turn: turnOn, note: "To see why, type in a terminal: " + typed(own, false, "service status")},
			saying(true, isStopped):  {icon: logo.Off, line: "Fipni is off", turn: turnOn},
			"[]":                     {icon: logo.Off, line: "Fipni is not installed as a service here"},
			"what?":                  {icon: logo.Off, line: "It cannot be told how Fipni is", note: "To see why, type in a terminal: " + typed(own, false, "service status")},
		} {
			d.set(func() { d.says = says })
			time.Sleep(every + time.Second)
			if v := at(); v != want {
				t.Errorf("%s: %+v, want %+v", says, v, want)
			}
		}
		// Opening the menu asks at once.
		d.set(func() { d.says = saying(true, isRunning) })
		clicks <- opened
		if v := at(); v.icon != logo.On {
			t.Errorf("the menu was opened: %+v", v)
		}
	})
}

// A computer that is busy may take longer to answer than the time between two questions.
func TestASlowAnswerIsShown(t *testing.T) {
	d := &desk{there: []program{own}, says: saying(true, isRunning), slow: every + 2*time.Second}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		if v := at(); v.line != "" {
			t.Errorf("nothing is known yet: %+v", v)
		}
		time.Sleep(time.Second)
		clicks <- opened // somebody who opens the menu in that time does not wait longer for it
		time.Sleep(d.slow - time.Second)
		if v := at(); v.line != "Fipni is running, since 17:20" {
			t.Errorf("it answered: %+v", v)
		}
		// Somebody opens the menu while it is being asked. That answer is shown, and it is
		// asked once more, as it may have been too early.
		time.Sleep(every)
		d.set(func() { d.says = saying(true, isStopped) })
		clicks <- opened
		time.Sleep(2 * d.slow)
		if v := at(); v.line != "Fipni is off" {
			t.Errorf("the menu was opened: %+v", v)
		}
	})

	// One that never answers is not waited for without an end.
	d = &desk{there: []program{own}, says: saying(true, isRunning), slow: time.Hour}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		time.Sleep(patience + time.Second)
		if v := at(); v.line != "It cannot be told how Fipni is" {
			t.Errorf("it does not answer: %+v", v)
		}
	})
}

// What Fipni said before it was turned off is not shown afterwards.
func TestAnAnswerFromBeforeIsNotShown(t *testing.T) {
	for _, takes := range []time.Duration{0, 3 * time.Second, 7 * time.Second} { // to turn it off
		d := &desk{there: []program{own}, says: saying(true, isRunning), takes: takes}
		shown(t, d, none, func(at func() view, clicks chan<- click) {
			at()
			d.set(func() { d.says, d.slow = saying(true, isStarting), 5*time.Second })
			clicks <- opened // it says "starting" to this, five seconds later
			at()
			clicks <- clickTurn
			for range 14 {
				if v := at(); v.line == "Fipni is starting" {
					t.Fatalf("it takes %v: an answer from before is shown: %+v", takes, v)
				}
				time.Sleep(time.Second)
			}
			if v := at(); v.line != "Fipni is off" {
				t.Errorf("it takes %v: %+v", takes, v)
			}
		})
	}
}

func TestNothingToTurnOn(t *testing.T) {
	d := &desk{}
	shown(t, d, some, func(at func() view, clicks chan<- click) {
		if v := at(); v.icon != logo.On || v.turn != "" || v.web != "http://127.0.0.1:8765/web/" {
			t.Errorf("one that was started by hand: %+v", v)
		}
		clicks <- clickTurn
		clicks <- clickWeb
		if at(); fmt.Sprint(d.did) != "[open http://127.0.0.1:8765/web/]" {
			t.Errorf("it did %q", d.did)
		}
	})
	d = &desk{}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		at()
		clicks <- clickWeb
		clicks <- clickTurn
		if at(); len(d.did) > 0 {
			t.Errorf("there is no Fipni, and it did %q", d.did)
		}
	})
}

func TestWhatIsSaidWhenItDoesNotWork(t *testing.T) {
	d := &desk{there: []program{own}, says: saying(true, isRunning)}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		at()
		click := func(what click) view {
			clicks <- what
			return at()
		}
		// To close the window is an answer, and nothing to complain about.
		d.set(func() { d.doErr = errDismissed })
		if v := click(clickTurn); v.note != "" || v.turn != turnOff || v.busy {
			t.Errorf("the person closed the window: %+v", v)
		}
		d.set(func() { d.doErr = errNobody })
		if v := click(clickTurn); !strings.Contains(v.note, typed(own, true, "service stop")) || !strings.HasPrefix(v.note, map[string]string{"": "Your system did not give", "_windows": "No window can ask you here"}[words]) {
			t.Errorf("nobody was allowed: %+v", v)
		}
		d.set(func() { d.doErr = errors.New("exit status 1") })
		if v := click(clickTurn); !strings.HasPrefix(v.note, "That did not work.") || !strings.Contains(v.note, typed(own, true, "service stop")) {
			t.Errorf("it failed: %+v", v)
		}
		// The person did what it said.
		time.Sleep(every)
		if v := at(); v.note == "" {
			t.Error("what to type is gone before it was typed")
		}
		d.set(func() { d.says = saying(true, isStopped) })
		time.Sleep(every)
		if v := at(); v.note != "" || v.line != "Fipni is off" {
			t.Errorf("it is done: %+v", v)
		}

		d.set(func() { d.says = saying(true, isRunning) })
		click(opened)
		d.set(func() { d.openErr = errors.New("no browser") })
		if v := click(clickWeb); v.note != "No browser opened. The web page is at http://127.0.0.1:9999/web/" {
			t.Errorf("no browser: %+v", v)
		}
		if v := click(clickLogin); !v.login || v.note != "" {
			t.Errorf("the tick: %+v", v)
		}
		d.setErr = errors.New("the disk is full")
		if v := click(clickLogin); !v.login || v.note != "That could not be changed: the disk is full" {
			t.Errorf("the tick stays, as it says how it is: %+v", v)
		}
		d.setErr = nil
		if v := click(clickLogin); v.login || v.note != "" {
			t.Errorf("the tick is gone: %+v", v)
		}
	})
}

// The administrator's rights are for the program that the administrator installed. When somebody
// else could have put another one there, it is not started with them, and nobody is asked.
func TestAProgramThatOthersCanChange(t *testing.T) {
	const others = "/own"
	d := &desk{there: []program{own, mine}, says: saying(true, isRunning), others: others}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		if v := at(); v.line != "Fipni is running, since 17:20" || v.note != "" {
			t.Errorf("how it is can be told all the same: %+v", v)
		}
		clicks <- clickTurn
		v := at()
		if len(d.did) > 0 {
			t.Fatalf("it did %q", d.did)
		}
		if v.busy || v.turn != turnOff || v.note != "Not done: somebody other than the administrator can change /own, and with that the program. See the guide to this icon" {
			t.Errorf("%+v", v)
		}
		if strings.Contains(v.note, "sudo") {
			t.Errorf("a person who types it would do what the icon does not: %+v", v)
		}
		// It cannot be told, so it is not done either.
		d.set(func() { d.others, d.howErr = "", errors.New("no such file") })
		clicks <- clickTurn
		if v := at(); len(d.did) > 0 || !strings.HasPrefix(v.note, "That did not work.") {
			t.Errorf("it did %q: %+v", d.did, v)
		}
		// It was put right.
		d.set(func() { d.howErr = nil })
		clicks <- clickTurn
		if v := at(); fmt.Sprint(d.did) != "[true service stop]" || v.line != "Fipni is off" || v.note != "" {
			t.Errorf("it did %q: %+v", d.did, v)
		}
	})
	// A person's own gets nobody's rights but theirs.
	d = &desk{there: []program{own, mine}, says: saying(false, isRunning), others: others}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		at()
		clicks <- clickTurn
		if v := at(); fmt.Sprint(d.did) != "[false service stop --just-me]" || v.note != "" {
			t.Errorf("it did %q: %+v", d.did, v)
		}
	})
}

// Outside the tests it is the real question, asked of the real file.
func TestItLooksAtTheRealProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want, wantErr := whocan.Changeable(self)
	if got, err := changeable(self); got != want || (err == nil) != (wantErr == nil) {
		t.Errorf("%q, %v, want %q, %v", got, err, want, wantErr)
	}
	if _, err := changeable(self + ".no"); err == nil {
		t.Error("a program that is not there")
	}
}

func TestSince(t *testing.T) {
	zone := time.FixedZone("", 2*60*60)
	now := time.Date(2026, 1, 1, 0, 30, 0, 0, zone)
	for at, want := range map[time.Time]string{
		time.Date(2025, 12, 31, 22, 5, 0, 0, time.UTC): "00:05",
		time.Date(2025, 12, 31, 21, 5, 0, 0, time.UTC): "2025-12-31 23:05",
		time.Date(2025, 1, 1, 0, 30, 0, 0, zone):       "2025-01-01 00:30",
	} {
		if got := since(at, now); got != want {
			t.Errorf("%v: %s, want %s", at, got, want)
		}
	}
}

// list is a stand-in for a system's list of what starts at the login.
type list struct{ starts string }

func (l *list) has(program string) (bool, bool) { return l.starts != "", l.starts == program }
func (l *list) write(program string) error      { l.starts = program; return nil }
func (l *list) remove() error                   { l.starts = ""; return nil }

func TestStartWithTheLogin(t *testing.T) {
	dir := t.TempDir()
	self, place := filepath.Join(dir, "downloads", "fipni-tray"), filepath.Join(dir, "mine", "bin", "fipni-tray")
	write := func(name, text string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte(text), 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	is := func(when, want string) {
		t.Helper()
		if text, err := os.ReadFile(place); string(text) != want {
			t.Errorf("%s: the copy is %q, %v", when, text, err)
		}
		if all, _ := os.ReadDir(filepath.Dir(place)); len(all) > 1 {
			t.Errorf("%s: something is left: %v", when, all)
		}
	}
	write(self, "one")
	entries := &list{}
	l := atLogin{entries, place, self}
	if err := l.renew(); err != nil || l.starts() {
		t.Errorf("off at first: %v", err)
	}
	is("nobody asked for it", "")
	if err := l.setStarts(true); err != nil || !l.starts() || entries.starts != place {
		t.Errorf("%v, starts %q", err, entries.starts)
	}
	is("the tick", "one")
	if info, err := os.Stat(place); err != nil || info.Mode()&0o100 == 0 && filepath.Separator == '/' {
		t.Errorf("it cannot be started: %v", err)
	}

	write(self, "a newer one")
	if err := l.renew(); err != nil {
		t.Error(err)
	}
	is("a newer one was started", "a newer one")
	// The copy itself runs: it stays as it is.
	if err := (atLogin{entries, place, place}).renew(); err != nil {
		t.Error(err)
	}
	is("the copy was started", "a newer one")

	if err := l.setStarts(false); err != nil || l.starts() {
		t.Errorf("no tick: %v", err)
	}
	write(self, "the newest")
	if err := l.renew(); err != nil {
		t.Error(err)
	}
	is("without the tick it is left alone", "a newer one")
	// The person has an entry of their own: it starts, and what it starts is not ours.
	entries.starts = "/another"
	if err := l.renew(); err != nil || !l.starts() {
		t.Error(err)
	}
	is("another entry", "a newer one")

	if err := errors.Join(os.Remove(place), os.Mkdir(place, 0o755)); err != nil {
		t.Fatal(err)
	}
	entries.starts = ""
	if err := l.setStarts(true); err == nil || !strings.Contains(err.Error(), "no ordinary file") || entries.starts != "" {
		t.Errorf("a folder is in the way: %v, starts %q", err, entries.starts)
	}
}

// Every message of the tray is there with its blanks filled, in both languages.
func TestTheMessagesFit(t *testing.T) {
	for _, lang := range []string{"en", "es"} {
		a := &app{desk: &desk{}, text: i18n.New(lang), now: time.Now}
		for _, is := range []string{isRunning, isStarting, isRetrying, isFailed, isStopped, byHand, notThere, notKnown, ""} {
			for _, doing := range []string{"", turnOn, turnOff} {
				a.is, a.doing = status{state: state{Is: is, Since: time.Now()}, program: own}, doing
				v := a.view()
				if text := v.line + v.note; strings.Contains(text, "%!") || strings.Contains(text, "tray_") || !slices.Contains([]string{logo.On, logo.Off, logo.Stopped}, v.icon) {
					t.Errorf("%s, %q, %q: %+v", lang, is, doing, v)
				}
			}
		}
	}
}

// What the program prints is what is read here.
func TestTheStateIsRead(t *testing.T) {
	var all []state
	if err := json.Unmarshal([]byte(saying(true, isRunning)), &all); err != nil || len(all) != 1 || !all[0].Own || all[0].Since.IsZero() || len(all[0].Listens) != 2 {
		t.Errorf("%+v, %v", all, err)
	}
}

// Clicking "Open in app window" calls desk.openApp, and openOnStart opens the
// web page once as soon as Fipni is found running (never repeating on ticks).
func TestOpenAppAndOpenOnStart(t *testing.T) {
	d := &desk{there: []program{own}, says: saying(true, isRunning)}
	shown(t, d, none, func(at func() view, clicks chan<- click) {
		at()
		clicks <- clickWebApp
		if at(); fmt.Sprint(d.did) != "[openApp http://127.0.0.1:9999/web/]" {
			t.Errorf("clickWebApp did %q", d.did)
		}
		d.set(func() { d.openErr = errors.New("no browser") })
		clicks <- clickWebApp
		if v := at(); v.note != "No browser opened. The web page is at http://127.0.0.1:9999/web/" {
			t.Errorf("clickWebApp error: %+v", v)
		}
	})

	d = &desk{there: []program{own}, says: saying(true, isRunning)}
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		clicks := make(chan click)
		a := &app{desk: d, text: i18n.New("en"), answers: none, openOnStart: true,
			now: func() time.Time { return time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC) }}
		over := make(chan bool)
		go func() {
			a.run(ctx, clicks, func(view) {})
			close(over)
		}()
		synctest.Wait()
		time.Sleep(every + time.Second)
		synctest.Wait()
		end()
		<-over
		if got := fmt.Sprint(d.did); got != "[open http://127.0.0.1:9999/web/]" {
			t.Errorf("openOnStart did %q, want a single open", got)
		}
	})
}
