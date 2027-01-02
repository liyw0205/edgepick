package retention

import (
	"errors"

	"github.com/liyw0205/edgepick/internal/maintenance"
)

// DeletePublication removes only an old, unpinned subscription revision.
// The subscription manager rechecks current/pinned state under its own lock.
func (m *Manager) DeletePublication(subscriptionID, revision string) error {
	if m.Blocked != nil && m.Blocked() {
		return maintenance.ErrBusy
	}
	release, err := m.Maintenance.Start("cleanup")
	if err != nil {
		return err
	}
	defer release()
	if m.subscriptions == nil {
		return errors.New("subscription manager unavailable")
	}
	return m.subscriptions.DeletePublication(subscriptionID, revision)
}
