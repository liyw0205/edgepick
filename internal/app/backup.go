package app

import (
	"errors"
	"fmt"
	"math"
	"net"
	"time"

	"github.com/liyw0205/edgepick/internal/backup"
	"github.com/liyw0205/edgepick/internal/scheduler"
	"github.com/liyw0205/edgepick/internal/subscription"
)

var ErrBackupBusy = errors.New("请等待优选、订阅生成、更新或配置恢复完成后操作")

func (a *App) Maintenance() bool {
	return a.Restart.State().Busy() || a.Coordinator.Busy() || a.restoring.Load() || a.Updater.Busy()
}

func (a *App) CreateBackup() (backup.Item, error) {
	release, err := a.Coordinator.Work()
	if err != nil {
		return backup.Item{}, err
	}
	defer release()
	if a.Maintenance() {
		return backup.Item{}, ErrBackupBusy
	}
	d := backup.Document{Format: "edgepick-config", FormatVersion: 1, CreatedAt: time.Now().UTC(), Version: a.Version, Config: a.Config(), Subscriptions: a.Subscriptions.Settings(), Schedules: a.Scheduler.Settings()}
	b, err := backup.Encode(d)
	if err != nil {
		return backup.Item{}, err
	}
	return a.Backups.Save(b)
}

func (a *App) RestoreBackup(id string, revision int64) (bool, error) {
	a.restoreMu.Lock()
	defer a.restoreMu.Unlock()
	if a.Maintenance() {
		return false, ErrBackupBusy
	}
	release, err := a.Coordinator.Start("restore")
	if err != nil {
		return false, err
	}
	defer release()
	_, d, err := a.Backups.Read(id)
	if err != nil {
		return false, err
	}
	a.restoring.Store(true)
	defer func() {
		// If rollback failed, keep writes blocked until restart recovers the journal.
		if !errors.Is(err, backup.ErrRollback) && !backup.Pending(a.Store) {
			a.restoring.Store(false)
		}
	}()
	if a.Updater.Busy() || a.Jobs.Active() != "" || a.Subscriptions.Busy() {
		return false, ErrBackupBusy
	}
	restart := false
	err = a.Scheduler.ReplaceSettings(d.Schedules, func(schedules []scheduler.Schedule) error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if revision != a.config.Revision {
			return ErrConflict
		}
		if a.config.Revision == math.MaxInt64 {
			return errors.New("configuration revision exhausted")
		}
		next := d.Config.Clone()
		if a.ShellMode {
			next.Server = a.ListeningServer
		}
		next.Revision = a.config.Revision + 1
		if next.Optimization.SortMetric == "proxyMeanMs" {
			next.Optimization.SortMetric = "tcpMeanMs"
		}
		if err := next.Validate(); err != nil {
			return err
		}
		restart = next.Server.Bind != a.ListeningServer.Bind || next.Server.Port != a.ListeningServer.Port
		if restart && (next.Server.Bind != a.config.Server.Bind || next.Server.Port != a.config.Server.Port) {
			listener, err := net.Listen("tcp", next.Server.Address())
			if err != nil {
				return fmt.Errorf("备份监听地址不可用: %w", err)
			}
			_ = listener.Close()
		}
		return a.Subscriptions.ReplaceSettings(d.Subscriptions, func(subs []subscription.Subscription) error {
			values := map[string]any{"config.json": next, "state/subscriptions.json": subs, "state/schedules.json": schedules}
			if err := backup.Commit(a.Store, values); err != nil {
				return err
			}
			a.config = next
			return nil
		})
	})
	return restart, err
}
