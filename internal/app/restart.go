package app

import (
	"errors"
	"github.com/liyw0205/edgepick/internal/restart"
)

func (a *App) PrepareRestart(revision int64) (restart.State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Maintenance() {
		return restart.State{}, errors.New("service maintenance is already running")
	}
	if revision != a.config.Revision {
		return restart.State{}, ErrConflict
	}
	return a.Restart.Prepare(a.config, a.ListeningServer, a.InstanceID, a.Version)
}
