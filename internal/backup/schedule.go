package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// A manual backup while the server runs: "fipni backup" cannot open the data
// itself (one writer), so it leaves a request file in the data folder, and the
// server answers with a result file. Only someone who can write in the data
// folder can ask. There is no way to ask through REST or MCP.
//
// The same route carries a person's other requests to the running server,
// such as "fipni undo": an empty request file asks for a backup; any other
// holds JSON naming its kind, which one of the Scheduler's Handlers answers.
const (
	requestDir    = "requests"
	requestSuffix = ".request"
	resultSuffix  = ".result"
	askingSuffix  = ".asking" // a request still being written

	maxRequestBytes = 64 << 10
)

// request is what a request file holds, for anything but a backup.
type request struct {
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

const (
	pollEvery  = 500 * time.Millisecond
	checkEvery = 30 * time.Second
	retryAfter = 15 * time.Minute
	// answerLimit stops "fipni backup" waiting for ever if the server dies
	// part way through.
	answerLimit = 10 * time.Minute
)

type reply struct {
	Result
	Answer json.RawMessage `json:"answer,omitempty"` // for requests other than backups
	Error  string          `json:"error"`
}

// Scheduler makes backups while the server runs.
type Scheduler struct {
	Store   *store.Store
	Options Options       // Kind is chosen by the scheduler
	Every   time.Duration // 0 turns scheduled backups off
	Log     *slog.Logger
	// Handlers answer requests other than backups, by kind.
	Handlers map[string]func(data []byte) ([]byte, error)

	lastCheck, notBefore time.Time

	// mu guards Every and Options.Keep, which SetSchedule changes while Run
	// works.
	mu sync.Mutex

	// BackupNow asks Run for a backup over asked; ended is closed when Run
	// ends, so that nobody waits for an answer that cannot come.
	setup sync.Once
	asked chan chan<- made
	ended chan struct{}
}

// made is Run's answer to BackupNow.
type made struct {
	result Result
	err    error
}

func (s *Scheduler) init() {
	s.setup.Do(func() { s.asked, s.ended = make(chan chan<- made), make(chan struct{}) })
}

// ErrEnding means Fipni is being stopped, so no backup was made.
var ErrEnding = i18n.Err("err_backup_ending")

// BackupNow has Run make a backup right away and waits for it, as "fipni backup"
// does from outside. Run makes one backup at a time and finishes the one it is
// at before it ends, so this can never cut one short or make two at once. If ctx
// ends first, the wait ends, not the backup.
func (s *Scheduler) BackupNow(ctx context.Context) (Result, error) {
	s.init()
	answer := make(chan made, 1)
	select {
	case s.asked <- answer:
	case <-s.ended:
		return Result{}, ErrEnding
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	select {
	case m := <-answer:
		return m.result, m.err
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

// SetSchedule changes, while it runs, the time between scheduled backups (0
// turns them off) and how many of them are kept. It counts from the next look
// whether a backup is due, half a minute later at most.
func (s *Scheduler) SetSchedule(every time.Duration, keep int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Every, s.Options.Keep = every, keep
}

// schedule is both numbers of the schedule at one moment. Whoever decides
// something reads them once and goes on with those: read apart, the time from one
// schedule could meet the number to keep of the next.
func (s *Scheduler) schedule() (every time.Duration, keep int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Every, s.Options.Keep
}

// Run works until ctx is cancelled. A backup that has started is finished first.
func (s *Scheduler) Run(ctx context.Context) {
	s.init()
	defer close(s.ended)
	// Answers left from an earlier run have nobody waiting for them. Requests
	// are kept: one may have arrived while the server was starting.
	for _, pattern := range []string{"*" + resultSuffix, "*" + partialSuffix} {
		old, _ := filepath.Glob(filepath.Join(s.Options.DataDir, requestDir, pattern))
		for _, name := range old {
			os.Remove(name)
		}
	}
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()
	for {
		s.answerRequests()
		// The clock on the wall is compared, not a long timer: timers stand
		// still while a computer sleeps.
		if now := s.Options.Now(); now.Sub(s.lastCheck) >= checkEvery || now.Before(s.lastCheck) {
			s.lastCheck = now
			s.RunDue()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case answer := <-s.asked:
			result, err := s.backup(Manual, 0)
			if err != nil {
				s.Log.Error("requested backup failed", "error", err)
			}
			answer <- made{result, err}
		}
	}
}

// due reports whether it is time for a scheduled backup, with this much time
// between them.
func (s *Scheduler) due(every time.Duration) (bool, error) {
	if every <= 0 {
		return false, nil
	}
	// A new install where nothing has happened yet has nothing to save.
	if empty, err := s.Store.Empty(); err != nil || empty {
		return false, err
	}
	all, err := List(s.Options.Dir, s.Store.InstallID())
	if err != nil {
		return false, err
	}
	now := s.Options.Now()
	for _, b := range all {
		// A backup dated in the future (the clock was wrong) does not count.
		if age := now.Sub(b.Created); b.Kind == Auto && age >= 0 && age < every {
			return false, nil
		}
	}
	return true, nil
}

// RunDue makes a scheduled backup if one is due. After a failure it waits a
// while before trying again. A schedule changed meanwhile counts from the next
// look: this one keeps as many as the schedule that asked for it.
func (s *Scheduler) RunDue() {
	if s.Options.Now().Before(s.notBefore) {
		return
	}
	every, keep := s.schedule()
	due, err := s.due(every)
	if err == nil && !due {
		return
	}
	if err == nil {
		_, err = s.backup(Auto, keep)
	} else {
		// A failed look before the backup, such as a folder that cannot be
		// listed, is recorded like a failed backup, so the health page shows
		// it, not only the log (M13, finding 44).
		err = i18n.Err("err_backup_look", err)
		if recordErr := s.Store.RecordBackup(store.BackupResult{At: s.Options.Now(), Kind: Auto, Error: err.Error()}); recordErr != nil {
			err = errors.Join(err, i18n.Err("err_backup_record", recordErr))
		}
	}
	if err != nil {
		s.notBefore = s.Options.Now().Add(retryAfter)
		s.Log.Error("SCHEDULED BACKUP FAILED; will try again", "in", retryAfter, "error", err)
	}
}

// backup makes a backup. keep is how many scheduled ones are left after a
// scheduled one; after another kind none is removed.
func (s *Scheduler) backup(kind string, keep int) (Result, error) {
	o := Options{DataDir: s.Options.DataDir, Dir: s.Options.Dir, Kind: kind, Keep: keep, Version: s.Options.Version, Now: s.Options.Now}
	result, err := Create(s.Store, o)
	if result.File != "" {
		s.Log.Info("backup made", "file", result.File, "old_removed", len(result.Removed))
		if result.Problems > 0 {
			s.Log.Warn("the data has problems, so no old backups were removed; run fipni check", "problems", result.Problems)
		}
	}
	return result, err
}

func (s *Scheduler) answerRequests() {
	dir := filepath.Join(s.Options.DataDir, requestDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // usually: nobody has asked yet
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), requestSuffix)
		if !ok {
			continue
		}
		name := filepath.Join(dir, e.Name())
		content, err := readSmall(name)
		if busy(err) {
			continue // still being renamed into place: read it next time
		}
		// Removing the request claims it.
		if removeErr := os.Remove(name); removeErr != nil {
			continue
		}
		var answer reply
		switch {
		case err != nil:
			answer.Error = err.Error()
		case len(content) == 0:
			result, err := s.backup(Manual, 0)
			answer.Result = result
			if err != nil {
				s.Log.Error("requested backup failed", "error", err)
				answer.Error = err.Error()
			}
		default:
			if answer.Answer, err = s.handle(content); err != nil {
				s.Log.Error("a request failed", "error", err)
				answer.Error = err.Error()
			}
		}
		data, err := json.Marshal(answer)
		if err == nil {
			temp := filepath.Join(dir, id+partialSuffix)
			if err = os.WriteFile(temp, data, 0o600); err == nil {
				err = os.Rename(temp, filepath.Join(dir, id+resultSuffix))
			}
		}
		if err != nil {
			s.Log.Error("could not answer a request", "error", err)
		}
	}
}

func readSmall(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxRequestBytes {
		return nil, errors.New("the request is not a small, ordinary file")
	}
	return os.ReadFile(name)
}

// handle answers a request other than a backup.
func (s *Scheduler) handle(content []byte) (json.RawMessage, error) {
	var r request
	if err := json.Unmarshal(content, &r); err != nil {
		return nil, fmt.Errorf("the request could not be read: %w", err)
	}
	handler := s.Handlers[r.Kind]
	if handler == nil {
		return nil, fmt.Errorf("this Fipni does not know requests of kind %q", r.Kind)
	}
	return handler(r.Data)
}

// ErrNoAnswer means the running Fipni did not take up a request.
var ErrNoAnswer = i18n.Err("err_no_answer")

// Request asks the Fipni serving dataDir for a manual backup and waits for it.
// It gives up if the request is not taken up within claimWithin.
func Request(ctx context.Context, dataDir string, claimWithin time.Duration) (Result, error) {
	answer, err := ask(ctx, dataDir, nil, claimWithin)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		err = i18n.Err("err_backup_wait", err)
	}
	return answer.Result, err
}

// Ask sends a request of another kind to the Fipni serving dataDir, and waits
// for its answer. It gives up if the request is not taken up within
// claimWithin.
func Ask(ctx context.Context, dataDir, kind string, data []byte, claimWithin time.Duration) ([]byte, error) {
	content, err := json.Marshal(request{Kind: kind, Data: data})
	if err != nil {
		return nil, err
	}
	answer, err := ask(ctx, dataDir, content, claimWithin)
	return answer.Answer, err
}

func ask(ctx context.Context, dataDir string, content []byte, claimWithin time.Duration) (reply, error) {
	var none reply
	ctx, cancel := context.WithTimeout(ctx, answerLimit)
	defer cancel()
	dir := filepath.Join(dataDir, requestDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return none, err
	}
	random := make([]byte, 8)
	rand.Read(random)
	id := hex.EncodeToString(random)
	request, result := filepath.Join(dir, id+requestSuffix), filepath.Join(dir, id+resultSuffix)
	// Written under another name first, so the server never reads half of it.
	asking := filepath.Join(dir, id+askingSuffix)
	if err := os.WriteFile(asking, content, 0o600); err != nil {
		return none, err
	}
	if err := os.Rename(asking, request); err != nil {
		os.Remove(asking)
		return none, err
	}
	defer os.Remove(request)

	ticker := time.NewTicker(pollEvery / 5)
	defer ticker.Stop()
	deadline := time.Now().Add(claimWithin)
	for {
		data, err := os.ReadFile(result)
		if err == nil {
			os.Remove(result)
			var answer reply
			if err := json.Unmarshal(data, &answer); err != nil {
				return none, err
			}
			if answer.Error != "" {
				return answer, errors.New(answer.Error)
			}
			return answer, nil
		}
		// Busy: the answer is still being renamed into place. Read it next time.
		if !errors.Is(err, fs.ErrNotExist) && !busy(err) {
			return none, err
		}
		if _, err := os.Lstat(request); err == nil && time.Now().After(deadline) {
			return none, ErrNoAnswer
		}
		select {
		case <-ctx.Done():
			return none, ctx.Err()
		case <-ticker.C:
		}
	}
}
