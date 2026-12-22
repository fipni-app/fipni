package cli

import (
	"log/slog"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/settings"
)

// liveSettings is what the web page's Settings works with: a change there is
// followed at once by core, the backup scheduler and the AI helper.
func liveSettings(dir string, service *core.Service, scheduler *backup.Scheduler, helper *aiHelper, log *slog.Logger) *settings.Manager {
	return &settings.Manager{Dir: dir, Service: service, Backups: scheduler, Log: log, Follow: func(now config.Config) {
		if every, err := now.Interval(); err == nil { // checked before it was saved
			scheduler.SetSchedule(every, now.BackupKeep)
		}
		helper.follow(now)
	}}
}
