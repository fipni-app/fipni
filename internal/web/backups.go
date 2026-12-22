package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/fipni-app/fipni/internal/settings"
	"github.com/fipni-app/fipni/internal/store"
)

// The server ends an answer after a minute, which is too short for these two on a
// large data folder or a slow line.
const (
	backupNowLimit = 10 * time.Minute
	downloadLimit  = time.Hour
)

// allowTime gives this one answer more time than the server gives the others.
func (h *handler) allowTime(w http.ResponseWriter, limit time.Duration) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(limit)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		h.log.Error("could not allow a long answer", "error", err)
	}
}

// cutAtStop ends this answer at once when Fipni is asked to stop, also while it
// waits for a slow browser: a stop must not wait for a long download. Called
// after allowTime, which would give the time back. The function it returns must
// be called before the answer's handler ends.
func (h *handler) cutAtStop(w http.ResponseWriter) (done func()) {
	cut := make(chan struct{})
	stop := context.AfterFunc(h.manager.Ending(), func() {
		defer close(cut)
		if err := http.NewResponseController(w).SetWriteDeadline(time.Unix(1, 0)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			h.log.Error("could not end a long answer", "error", err)
		}
	})
	return func() {
		if !stop() {
			<-cut
		}
	}
}

// backupAllowed says whether a button about backups may do its work: it was
// pressed on this site by the person, who gave the web password with it. If not,
// it has answered already, with the message named by refused. The proof is for
// what takes a while before it acts.
func (h *handler) backupAllowed(w http.ResponseWriter, r *http.Request, session string, owner bool, refused string) (proof store.WebProof, ok bool) {
	if !h.changeAllowed(w, r, session, owner, "web_settings_refused") {
		return proof, false
	}
	if h.manager.Backups == nil {
		h.message(w, r, http.StatusNotFound, "web_not_found", true)
		return proof, false
	}
	proof, status, problem, err := h.confirm(w, r, session)
	if err != nil {
		h.failed(w, r, err)
		return proof, false
	}
	if problem != "" {
		h.showSettings(w, r, session, said{status: status, problem: h.text.T(refused, h.text.T(problem))})
		return proof, false
	}
	return proof, true
}

// backupNow makes a backup while the person waits. Fipni never removes such a
// backup by itself, so a program that only copied the browser's session could
// fill the disk with them: that is why it asks for the web password.
func (h *handler) backupNow(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	if _, ok := h.backupAllowed(w, r, session, owner, "web_backup_now_refused"); !ok {
		return
	}
	// Not the request's own context: that one ends if the browser goes, or after
	// the minute the server allows for reading a request, and the backup would
	// be made all the same with nobody told.
	h.allowTime(w, backupNowLimit+time.Minute)
	ctx, stop := context.WithTimeout(context.WithoutCancel(r.Context()), backupNowLimit)
	defer stop()
	result, err := h.manager.BackupNow(ctx)
	switch {
	case errors.Is(err, settings.ErrBackingUp):
		h.showSettings(w, r, session, said{status: http.StatusConflict, problem: h.text.Error(err)})
	case errors.Is(err, context.DeadlineExceeded):
		h.showSettings(w, r, session, said{status: http.StatusGatewayTimeout, problem: h.text.T("web_backup_now_slow")})
	case err != nil:
		h.showSettings(w, r, session, said{status: http.StatusInternalServerError, problem: h.text.T("web_backup_now_failed", h.text.Error(err))})
	case result.Problems > 0:
		http.Redirect(w, r, settingsPath+"?done=backup_problems", http.StatusSeeOther)
	default:
		http.Redirect(w, r, settingsPath+"?done=backup", http.StatusSeeOther)
	}
}

// download sends the person the latest backup. It holds every page, the trash
// and all versions, so it asks for the web password; which file is sent is never
// up to the request.
func (h *handler) download(w http.ResponseWriter, r *http.Request, session string, owner bool) {
	proof, ok := h.backupAllowed(w, r, session, owner, "web_backup_download_refused")
	if !ok {
		return
	}
	h.allowTime(w, downloadLimit) // checking a large one takes a while too
	defer h.cutAtStop(w)()
	file, latest, err := h.manager.OpenLatestBackup(h.stillHolds(proof))
	if errors.Is(err, store.ErrWebSessionOver) {
		h.failed(w, r, err)
		return
	}
	if err != nil {
		h.log.Error("could not send the latest backup", "error", err)
		h.showSettings(w, r, session, said{status: http.StatusInternalServerError, problem: h.text.T("web_backup_download_refused", h.text.Error(err))})
		return
	}
	defer file.Close()
	header := w.Header()
	header.Set("Content-Type", "application/zip")
	// The name is Fipni's own (backup.List takes no other), so it needs no escaping.
	header.Set("Content-Disposition", `attachment; filename="`+filepath.Base(latest.File)+`"`)
	header.Set("Content-Length", strconv.FormatInt(latest.Size, 10))
	if _, err := io.CopyN(w, file, latest.Size); err != nil {
		h.log.Warn("the latest backup was not sent whole", "error", err)
	}
}

// fileSize shows a size as people read it, such as "3.4 MB".
func fileSize(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f kB", float64(n)/1e3)
}
