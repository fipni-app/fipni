package cli

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/settings"
)

// What is saved on the Settings page reaches the parts of a running Fipni that
// keep settings of their own: the backup scheduler and the AI helper.
func TestSavedSettingsReachTheRunningParts(t *testing.T) {
	in := newInstall(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	model, texts := countingModel(t)
	if _, err := in.service.Create("alice", newPage("one")); err != nil {
		t.Fatal(err)
	}
	scheduler := &backup.Scheduler{Store: in.store, Every: 24 * time.Hour, Log: quiet, Options: backup.Options{Keep: 14}}
	helper := &aiHelper{ctx: context.Background(), service: in.service, pages: in.store, log: quiet}
	defer helper.close()
	manager := liveSettings(context.Background(), in.dir, in.service, scheduler, helper, quiet)
	save := func(changes ...settings.Change) {
		t.Helper()
		if _, err := manager.Change(changes, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	save(settings.Change{Name: "backup_every", Value: "6h"}, settings.Change{Name: "backup_keep", Value: "3"})
	if scheduler.Every != 6*time.Hour || scheduler.Options.Keep != 3 {
		t.Errorf("scheduler: every %v, keep %d", scheduler.Every, scheduler.Options.Keep)
	}
	save(settings.Change{Name: "backup_every", Value: "off"})
	if scheduler.Every != 0 {
		t.Errorf("scheduled backups are still on: %v", scheduler.Every)
	}
	save(settings.Change{Name: "ai_url", Value: model.AIURL}, settings.Change{Name: "ai_model", Value: model.AIModel})
	eventually(t, "the page sent to the model", func() bool { return texts.Load() == 1 })
	save(settings.Change{Name: "ai_url", Reset: true})
	if helper.stop != nil {
		t.Error("the AI helper still runs")
	}
}
