package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/capikit/capibox/internal/backup"
	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/update"
)

// updates returns the release checker, or nil when update checks are off. It
// looks for a new release shortly after start and then twice a day.
func (a *App) updates(ctx context.Context) *update.Checker {
	if !a.Cfg.UpdateCheck {
		return nil
	}
	k := &update.Checker{Client: &update.Client{Repository: a.Cfg.UpdateRepository, Key: a.Cfg.UpdatePublicKey,
		API: a.Cfg.UpdateAPIURL, Download: a.Cfg.UpdateDownloadURL}, Current: Version,
		RequestFile: a.Cfg.UpdateRequestFile, Every: 12 * time.Hour}
	go func() {
		t := time.NewTimer(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				k.Refresh(ctx)
				if st := k.Status(ctx, false); st.Available {
					a.Log.Info("a new capibox release is available", "current", Version, "latest", st.Latest.Version)
				}
				t.Reset(12 * time.Hour)
			}
		}
	}()
	return k
}

// autoUpdates installs new releases on its own when an administrator chose
// so (Settings > Server > Updates, or update.auto in the configuration). It takes the
// panel's path: a backup, then the request the root updater acts on. Nil
// when update checks are off.
func (a *App) autoUpdates(ctx context.Context, k *update.Checker) *update.Auto {
	if k == nil {
		return nil
	}
	au := &update.Auto{Source: k, Defaults: update.AutoSettings{Mode: a.Cfg.UpdateAuto, Schedule: a.Cfg.UpdateAutoSchedule},
		Get: a.Store.Setting, Set: a.Store.SetSetting,
		Apply: func(ctx context.Context, version string) (string, error) {
			var backupFirst func(context.Context) (string, error)
			if a.Backups != nil {
				backupFirst = func(ctx context.Context) (string, error) {
					info, err := a.Backups.Create(ctx, "update")
					if errors.Is(err, backup.ErrBusy) {
						// someone else is backing up (a manual update, say): try again later
						err = fmt.Errorf("%w: %w", update.ErrBusy, err)
					}
					return info.Name, err
				}
			}
			return k.RequestWithBackup(ctx, version, backupFirst)
		},
		Audit: func(ctx context.Context, action, version string, details map[string]any) {
			a.Log.Info("automatic update", "action", action, "version", version)
			if err := a.Store.Audit(ctx, domain.AuditEvent{Actor: domain.ActorSystem, Action: action,
				Target: version, TargetName: version, Details: details}); err != nil {
				a.Log.Warn("audit failed", "error", err)
			}
		}}
	if d := au.Defaults.Normalize(); d.Validate() != nil {
		a.Log.Warn("update.auto / update.auto_schedule are not valid; only notifying", "error", d.Validate())
	}
	if !a.Cfg.Paused {
		go au.Run(ctx)
	}
	return au
}
