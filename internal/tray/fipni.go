package tray

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"time"
)

// usual is where Fipni takes connections from this computer when nobody chose otherwise.
const usual = "127.0.0.1:8765"

// program is an installed Fipni.
type program struct {
	path string
	own  bool // it runs under a user of its own
}

// state is how one service is, as "fipni service status --json" says it.
type state struct {
	Own     bool      `json:"own"`
	Is      string    `json:"is"`
	Since   time.Time `json:"since"`
	Listens []string  `json:"listens"`
}

// What state.Is can be: the words of internal/service, which a test compares, and ours.
const (
	isRunning  = "running"
	isStarting = "starting"
	isRetrying = "retrying" // it stopped with an error, and will be started again
	isFailed   = "failed"
	isStopped  = "stopped"

	byHand   = "by hand"   // no service, and a Fipni answers
	notThere = "not there" // no service, and nothing answers
	notKnown = "not known" // there is an installed program, and it does not say
)

// status is what was found out about Fipni.
type status struct {
	state   state
	program program // the installed program that it is about
	web     string  // the address of the web page; "" when there is none to open
}

// How long the installed program may take to say how Fipni is.
const patience = 20 * time.Second

// look finds out how Fipni is.
func look(ctx context.Context, desk desktop, answers func(context.Context) bool) status {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	programs := desk.programs()
	var silent *program
	for i, p := range programs {
		text, err := desk.ask(ctx, p, "service", "status", "--json")
		var all []state
		if err != nil || json.Unmarshal(text, &all) != nil {
			if silent == nil {
				silent = &programs[i]
			}
			continue
		}
		// Every program can tell of both kinds of service. The one that runs counts, and then
		// one whose program is there: a service can be left over from a deleted one.
		for _, wanted := range []func(state) bool{
			func(s state) bool { return s.Is == isRunning },
			func(s state) bool { return of(s, programs).path != "" },
			func(state) bool { return true },
		} {
			for _, s := range all {
				if known(s.Is) && wanted(s) {
					return found(ctx, s, programs, answers)
				}
			}
		}
	}
	switch {
	case answers(ctx):
		return status{state: state{Is: byHand}, web: page(usual)}
	case silent != nil:
		return status{state: state{Is: notKnown}, program: *silent}
	}
	return status{state: state{Is: notThere}}
}

func known(is string) bool {
	switch is {
	case isRunning, isStarting, isRetrying, isFailed, isStopped:
		return true
	}
	return false
}

// of is the installed program that a service belongs to, if it is there.
func of(s state, programs []program) program {
	for _, p := range programs {
		if p.own == s.Own {
			return p
		}
	}
	return program{}
}

func found(ctx context.Context, s state, programs []program, answers func(context.Context) bool) status {
	is := status{state: s, program: of(s, programs)}
	switch {
	case is.program.path == "":
		// The service is there and its program is not where Fipni puts it. So there is
		// nothing to turn it on or off with.
		is.state.Is = notThere
		if s.Is == isRunning {
			is.state.Is = byHand
		}
	case s.Is == isStopped && answers(ctx):
		// It is off, and something else answers in its place: another Fipni that was started by
		// hand, or a program that only looks like one. It cannot be told from here, and people
		// type their password into that page. So it is said, and not opened.
		return status{state: state{Is: byHand}}
	}
	if s.Is != isRunning {
		return is
	}
	for _, address := range s.Listens {
		if is.web == "" {
			is.web = page(address)
		}
	}
	if len(s.Listens) == 0 && answers(ctx) { // the system did not say
		is.web = page(usual)
	}
	return is
}

// page is the address of the web page of a Fipni that listens there, or "" when that is not an
// address that only this computer reaches. Those for other computers are encrypted, and a
// browser here would warn of the certificate.
func page(listens string) string {
	at, err := netip.ParseAddrPort(listens)
	if err != nil || !at.Addr().IsLoopback() || at.Addr().Zone() != "" {
		return ""
	}
	return "http://" + at.String() + "/web/"
}

// answersAt says whether a Fipni takes connections at an address of this computer. It is asked
// without a key, as there is none here, and refuses in the way that only Fipni does. It writes
// nothing down about that, and counts it as no wrong try.
func answersAt(ctx context.Context, address string) bool {
	client := http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true}, // and no proxy, whatever is set
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/api/v1/agents", nil)
	if err != nil {
		return false
	}
	reply, err := client.Do(r)
	if err != nil {
		return false
	}
	defer reply.Body.Close()
	var out struct {
		Error struct{ Code string }
	}
	text, err := io.ReadAll(io.LimitReader(reply.Body, 1<<16))
	return err == nil && reply.StatusCode == http.StatusUnauthorized &&
		json.Unmarshal(text, &out) == nil && out.Error.Code == "unauthorized"
}
