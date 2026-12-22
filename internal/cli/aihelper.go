package cli

import (
	"context"
	"log/slog"
	"sync"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
)

// aiHelper runs the AI helper of "fipni serve": while the person has it on, a
// worker sends pages to the model in the background. follow starts it, moves it
// to another model or address, and stops it, while Fipni runs.
type aiHelper struct {
	ctx     context.Context // the server's: when it ends, so does the worker
	service *core.Service
	pages   ai.Pages
	log     *slog.Logger

	mu         sync.Mutex
	url, model string // what the worker running now uses
	stop       func() // stops the worker and waits until it has; nil when none runs
	closed     bool
}

// follow does what these settings say about the helper. The worker of the
// settings before stops first, so that two never write at once; if nothing
// about the helper changed, it goes on undisturbed.
func (h *aiHelper) follow(settings config.Config) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || (h.stop != nil && h.url == settings.AIURL && h.model == settings.AIModel) {
		return
	}
	h.end()
	client := ai.New(settings) // nil when the helper is off
	h.service.UseAI(client)
	if client == nil {
		return
	}
	h.url, h.model = settings.AIURL, settings.AIModel
	worker := &ai.Worker{Client: client, Pages: h.pages, Log: h.log}
	h.service.UseAIStatus(worker.Status)
	working, stop := context.WithCancel(h.ctx)
	worked := make(chan struct{})
	go func() {
		defer close(worked)
		worker.Run(working)
	}()
	h.stop = func() {
		stop()
		<-worked
	}
}

func (h *aiHelper) end() {
	if h.stop != nil {
		h.stop()
		h.stop = nil
	}
}

// close stops the worker for good, before the store is closed.
func (h *aiHelper) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.end()
}
