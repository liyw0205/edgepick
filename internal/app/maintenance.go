package app

import (
	"context"
	"time"
)

func (a *App) runMaintenance() {
	ctx, cancel := context.WithCancel(context.Background())
	a.backgroundCancel = cancel
	a.backgroundWG.Add(1)
	go func() {
		defer a.backgroundWG.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.MaintenanceTick(time.Now().UTC())
			}
		}
	}()
}

// MaintenanceTick never fetches sources or starts a full optimization.
func (a *App) MaintenanceTick(now time.Time) {
	if a.Maintenance() {
		return
	}
	c := a.Config()
	if c.Retention.Enabled {
		last, err := a.Retention.LastRun()
		if err == nil && (last.CheckedAt.IsZero() || now.Sub(last.CheckedAt) >= time.Hour) {
			_, _ = a.Retention.Apply(c, "")
		}
	}
	if !c.Health.Enabled {
		return
	}
	states := a.Health.States()
	settings := c.Health.Effective()
	for _, profile := range []string{"official", "relay"} {
		state := states[profile]
		if state.State == "running" || !state.StartedAt.IsZero() && now.Sub(state.StartedAt) < time.Duration(settings.IntervalMinutes)*time.Minute {
			continue
		}
		if _, err := a.Health.Start(c, profile); err == nil {
			return
		}
	}
}
