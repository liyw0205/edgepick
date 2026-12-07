package updater

import (
	"errors"
	"os"
	"sort"
)

const historyLimit = 50

// Merge the recovery journal at read time, including results written by old helpers.
func (m *Manager) History() ([]State, error) {
	m.State()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.historyLocked()
}

func (m *Manager) historyLocked() ([]State, error) {
	var archived []State
	if err := m.store.ReadJSON("updates/history.json", &archived); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	items := make([]State, 0, len(archived)+1)
	seen := map[string]bool{}
	for _, state := range append([]State{m.state}, archived...) {
		if state.ID == "" || state.Phase == "" || seen[state.ID] {
			continue
		}
		seen[state.ID] = true
		items = append(items, state)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].StartedAt.After(items[j].StartedAt) })
	if len(items) > historyLimit {
		items = items[:historyLimit]
	}
	return items, nil
}

func (m *Manager) archiveLocked() error {
	items, err := m.historyLocked()
	if err != nil {
		return err
	}
	return m.store.WriteJSON("updates/history.json", items)
}
