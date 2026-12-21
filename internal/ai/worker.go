package ai

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/store"
)

// Pages is what the worker needs from the store.
type Pages interface {
	AIWaiting(model string, limit int) ([]store.AIWaiting, error)
	AIPage(id string) (store.Page, error)
	SaveAIVector(v store.AIVector) error
	AIForget() (int64, error)
}

// Every is how long the worker waits, when nothing is waiting, before it
// looks for changed pages again: one small query, so a page is found by
// meaning soon after it is written. Retry is the wait after a failure, so a
// model server that is off is not asked every few seconds.
const (
	Every = 2 * time.Second
	Retry = 30 * time.Second
)

// Worker sends pages to the model in the background, after they are saved,
// and keeps the numbers. It is never in the way of a change: if the model
// is down, slow or wrong, pages are saved as usual and wait their turn.
type Worker struct {
	Client *Client
	Pages  Pages
	Log    *slog.Logger
	// Every and Retry are the waits; 0 means the constants of those names.
	Every, Retry time.Duration

	mu     sync.Mutex
	status Status

	// refused holds the pages the model refused on their own while others
	// were sent, by page ID, with the fingerprint of the text it refused.
	// They are left out until their text changes, or Fipni starts again, so
	// that one page can never hold up the rest. Only Once uses it, and Run
	// calls Once one at a time.
	refused map[string]string
}

// Status is what the worker has done since Fipni started, for the health page.
type Status struct {
	Sent      int       // pages sent
	LastSent  time.Time // when the last ones were done
	LastError string    // the latest failure, in English; empty after a success
	ErrorAt   time.Time
	// ModelReads is how many tokens the model reads at once, as its server
	// says; 0 while it has not said.
	ModelReads int
}

// Status returns a copy of the worker's status.
func (w *Worker) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

// Run works until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	every, retry := w.Every, w.Retry
	if every == 0 {
		every = Every
	}
	if retry == 0 {
		retry = Retry
	}
	var asking sync.WaitGroup
	defer asking.Wait()
	asking.Go(func() { w.askModelReads(ctx, retry) })
	for {
		more, err := w.Once(ctx)
		if ctx.Err() != nil {
			return
		}
		w.record(err)
		wait := every
		if err != nil {
			wait = retry
		} else if more {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// askModelReads asks once how much the model reads at once, and again every
// retry only while nothing answers. It runs beside the sending of pages, which
// never waits for it, and it only tells the health page: a failure here is no
// failure of the helper, so it is not logged.
func (w *Worker) askModelReads(ctx context.Context, retry time.Duration) {
	for {
		if tokens, answered := w.Client.ModelReads(ctx); answered {
			w.mu.Lock()
			w.status.ModelReads = tokens
			w.mu.Unlock()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
		}
	}
}

// toSend is one page in a batch: its row, and the text of each chunk.
type toSend struct {
	vector store.AIVector
	path   string
	texts  []string
}

// Once does one batch: it forgets the numbers of trashed pages, then cuts
// waiting pages into chunks until it has MaxBatch of them or more, and sends
// those. A page is always sent whole, with all its chunks. more says whether
// the batch was full, so more may be waiting. It looks further down the list
// than one batch, so that pages it cannot send (changed outside Fipni, or
// refused by the model) do not hold up others.
//
// When the model answers a batch of several pages with an error, the pages
// are sent again one at a time (oneByOne), so that one page the model
// refuses does not stop the others.
func (w *Worker) Once(ctx context.Context) (more bool, err error) {
	if _, err := w.Pages.AIForget(); err != nil {
		return false, err
	}
	model := w.Client.Model()
	waiting, err := w.Pages.AIWaiting(model, 4*MaxBatch)
	if err != nil || len(waiting) == 0 {
		return false, err
	}
	var pages []toSend
	var texts []string
	for _, item := range waiting {
		if len(texts) >= MaxBatch {
			break
		}
		page, err := w.Pages.AIPage(item.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue // trashed or moved since: seen again next time if in use
		}
		if err != nil {
			// A page that cannot be read, such as one changed outside Fipni,
			// is left out; the others go on.
			w.Log.Warn("AI helper: page not sent", "path", item.Path, "error", err)
			continue
		}
		if page.ChangedOutside {
			// Fipni has not accepted this text (fipni accept or revert decides).
			continue
		}
		if hash, ok := w.refused[page.ID]; ok && hash == page.Hash {
			continue // the model refused this text: it waits until it changes
		}
		one := toSend{path: item.Path, vector: store.AIVector{PageID: page.ID, Hash: page.Hash, Model: model,
			Characters: utf8.RuneCountInString(page.Title + "\n\n" + page.Content)}}
		for _, c := range Chunks(page.Title, page.Content) {
			one.texts = append(one.texts, c.Text)
			one.vector.Chunks = append(one.vector.Chunks, store.AIChunk{Start: c.Start, End: c.End, HeadingAt: c.HeadingAt})
		}
		texts = append(texts, one.texts...)
		pages = append(pages, one)
	}
	if len(texts) == 0 {
		return false, nil
	}
	more = len(texts) >= MaxBatch
	numbers, err := w.Client.Documents(ctx, texts)
	if err != nil {
		if len(pages) == 1 && more && refusal(err) && ctx.Err() == nil {
			// One page that fills a batch by itself is always the newest
			// waiting, and the pages behind it would never be sent: refused,
			// it is left out like one refused among others.
			w.leaveOut(pages[0], err)
			return true, nil
		}
		if len(pages) == 1 || unreached(err) || ctx.Err() != nil {
			return false, err
		}
		return more, w.oneByOne(ctx, pages, err)
	}
	next := 0 // the first of numbers that belongs to the page at hand
	for i, page := range pages {
		if err := w.save(page, numbers[next:next+len(page.texts)]); err != nil {
			w.sent(i, next, model) // the pages saved before this one count
			return false, err
		}
		next += len(page.texts)
	}
	w.sent(len(pages), len(texts), model)
	return more, nil
}

// oneByOne sends a failed batch's pages one at a time. A page the model
// refuses (refusal) while others go through is named in the log and left out
// until it changes. A page that fails another way, such as a server that is
// busy for a moment, is not to blame: it waits for the next try, and that
// failure is returned once the others are done. If every page fails, the model
// is not working at all: nothing is left out, and the batch's failure is
// returned, to be tried again later.
func (w *Worker) oneByOne(ctx context.Context, pages []toSend, failed error) error {
	var done, chunks int
	var refused []toSend
	var why []error
	var later error // the first failure that was no refusal
	for _, page := range pages {
		numbers, err := w.Client.Documents(ctx, page.texts)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if unreached(err) {
			// The server went away meanwhile: no page is to blame.
			w.sent(done, chunks, w.Client.Model())
			return err
		}
		if err != nil {
			if refusal(err) {
				refused, why = append(refused, page), append(why, err)
			} else if later == nil {
				later = err
			}
			continue
		}
		if err := w.save(page, numbers); err != nil {
			w.sent(done, chunks, w.Client.Model()) // the pages saved before this one count
			return err
		}
		done++
		chunks += len(page.texts)
	}
	if done == 0 {
		return failed
	}
	for i, page := range refused {
		w.leaveOut(page, why[i])
	}
	w.sent(done, chunks, w.Client.Model())
	return later
}

// leaveOut keeps a page the model refused from being sent again until its
// text changes, and names it in the log.
func (w *Worker) leaveOut(page toSend, why error) {
	if w.refused == nil {
		w.refused = map[string]string{}
	}
	w.refused[page.vector.PageID] = page.vector.Hash
	w.Log.Warn("AI helper: page not sent; it waits until it changes", "path", page.path, "error", why)
}

// save keeps one page's numbers: each chunk's own, and their average for
// the whole page.
func (w *Worker) save(page toSend, numbers [][]float32) error {
	v := page.vector
	for i := range v.Chunks {
		v.Chunks[i].Numbers = numbers[i]
	}
	v.Numbers = average(numbers)
	if err := w.Pages.SaveAIVector(v); err != nil {
		return err
	}
	delete(w.refused, v.PageID) // refused once, sent now
	return nil
}

// sent counts pages done, for the health page and the log.
func (w *Worker) sent(pages, chunks int, model string) {
	if pages == 0 {
		return
	}
	w.mu.Lock()
	w.status.Sent += pages
	w.status.LastSent = time.Now()
	w.mu.Unlock()
	w.Log.Info("AI helper: pages done", "pages", pages, "chunks", chunks, "model", model)
}

// unreached says whether err means that the model server could not be
// reached or did not answer in time (a network error), rather than that it
// answered with an error. Then no page is to blame, and sending the pages
// one at a time would only wait longer.
func unreached(err error) bool {
	var n net.Error
	return errors.As(err, &n)
}

// refusal says whether err is the model server turning down the text it was
// sent: 400 (a bad request), 413 (too large) or 422 (cannot be read). Only then
// is a page to blame. Any other answer, such as 429 (too many requests) or 500
// to 504 (the server in trouble), and no answer at all, can pass by itself: the
// page is tried again later. 401, 403 and 404 (no entry, or no such model) are
// about the server, never one page.
func refusal(err error) bool {
	var answered *StatusError
	if !errors.As(err, &answered) {
		return false
	}
	switch answered.Code {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// average makes one list of numbers for a whole page from its chunks' lists,
// all of the same length. A page of one chunk keeps that chunk's list as it
// is.
func average(lists [][]float32) []float32 {
	if len(lists) == 1 {
		return lists[0]
	}
	sum := make([]float64, len(lists[0]))
	for _, list := range lists {
		for i, x := range list {
			sum[i] += float64(x)
		}
	}
	// Scaled to length 1, so the sum does as well as the average. Lists that
	// cancel each other out, which real text should never do, cannot be
	// scaled: the page's beginning stands for it then.
	if list, ok := unit(sum); ok {
		return list
	}
	return lists[0]
}

// record keeps the latest failure, and logs it only when it is new, so a
// model server that is off does not fill the log every few seconds.
func (w *Worker) record(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		if w.status.LastError != "" {
			w.Log.Info("AI helper: working again")
		}
		w.status.LastError = ""
		return
	}
	if err.Error() != w.status.LastError {
		w.Log.Warn("AI helper: pages not sent; they wait for the next try", "error", err)
	}
	w.status.LastError, w.status.ErrorAt = err.Error(), time.Now()
}
