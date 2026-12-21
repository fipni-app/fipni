package ai

import (
	"context"
	"errors"
	"log/slog"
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

// Once does one batch: it forgets the numbers of trashed pages, then cuts
// waiting pages into chunks until it has MaxBatch of them or more, and sends
// those. A page is always sent whole, with all its chunks. more says whether
// the batch was full, so more may be waiting. It looks further down the list
// than one batch, so that pages it cannot send (changed outside Fipni) do not
// hold up others.
func (w *Worker) Once(ctx context.Context) (more bool, err error) {
	if _, err := w.Pages.AIForget(); err != nil {
		return false, err
	}
	model := w.Client.Model()
	waiting, err := w.Pages.AIWaiting(model, 4*MaxBatch)
	if err != nil || len(waiting) == 0 {
		return false, err
	}
	var pages []store.AIVector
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
		v := store.AIVector{PageID: page.ID, Hash: page.Hash, Model: model,
			Characters: utf8.RuneCountInString(page.Title + "\n\n" + page.Content)}
		for _, c := range Chunks(page.Title, page.Content) {
			texts = append(texts, c.Text)
			v.Chunks = append(v.Chunks, store.AIChunk{Start: c.Start, End: c.End, HeadingAt: c.HeadingAt})
		}
		pages = append(pages, v)
	}
	if len(texts) == 0 {
		return false, nil
	}
	numbers, err := w.Client.Documents(ctx, texts)
	if err != nil {
		return false, err
	}
	next := 0 // the first of numbers that belongs to the page at hand
	for _, page := range pages {
		own := numbers[next : next+len(page.Chunks)]
		next += len(page.Chunks)
		for i := range page.Chunks {
			page.Chunks[i].Numbers = own[i]
		}
		page.Numbers = average(own)
		if err := w.Pages.SaveAIVector(page); err != nil {
			return false, err
		}
	}
	w.mu.Lock()
	w.status.Sent += len(pages)
	w.status.LastSent = time.Now()
	w.mu.Unlock()
	w.Log.Info("AI helper: pages done", "pages", len(pages), "chunks", len(texts), "model", model)
	return len(texts) >= MaxBatch, nil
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
