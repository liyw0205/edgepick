package subscription

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

// PublicationVersion is safe for API responses: it contains no subscription key or links.
type PublicationVersion struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	NodeCount int       `json:"nodeCount"`
	Current   bool      `json:"current"`
	Pinned    bool      `json:"pinned"`
}

var publicationIDRE = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[a-f0-9]{12}$`)
var historyMu sync.Mutex

// ListPublications returns validated publication metadata newest first.
func (m *Manager) ListPublications(id string) ([]PublicationVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.findItemLocked(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	pins, err := m.readPins()
	if err != nil {
		return nil, err
	}
	dir := m.store.Path(filepath.Join("subscriptions", id))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []PublicationVersion{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]PublicationVersion, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		revision := entry.Name()[:len(entry.Name())-5]
		if !publicationIDRE.MatchString(revision) {
			continue
		}
		p, err := m.readPublication(id, revision)
		if err != nil {
			continue
		}
		out = append(out, PublicationVersion{ID: revision, CreatedAt: p.CreatedAt, NodeCount: len(p.Nodes), Current: revision == item.CurrentRevision, Pinned: pins[id][revision]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// PinPublication prevents retention from removing a revision. UnpinPublication clears it.
func (m *Manager) PinPublication(id, revision string, pin bool) error {
	if !publicationIDRE.MatchString(revision) {
		return errors.New("invalid publication revision")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.findItemLocked(id); !ok {
		return os.ErrNotExist
	}
	if _, err := m.readPublication(id, revision); err != nil {
		return err
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	pins, err := m.readPins()
	if err != nil {
		return err
	}
	if pins[id] == nil {
		pins[id] = map[string]bool{}
	}
	if pin {
		pins[id][revision] = true
	} else {
		delete(pins[id], revision)
		if len(pins[id]) == 0 {
			delete(pins, id)
		}
	}
	return m.store.WriteJSON("state/subscription-pins.json", pins)
}

// RollbackPublication atomically switches the current pointer after validating the full revision.
func (m *Manager) RollbackPublication(id, revision string) (Subscription, error) {
	if !publicationIDRE.MatchString(revision) {
		return Subscription{}, errors.New("invalid publication revision")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.findIndexLocked(id)
	if !ok {
		return Subscription{}, os.ErrNotExist
	}
	p, err := m.readPublication(id, revision)
	if err != nil {
		return Subscription{}, err
	}
	if p.ID != revision || p.SubscriptionRevision > m.items[i].Revision || len(p.Nodes) == 0 {
		return Subscription{}, fmt.Errorf("invalid or stale publication revision")
	}
	for _, f := range []string{"vless", "v2ray", "clash", "singbox"} {
		if len(p.Files[f]) == 0 {
			return Subscription{}, fmt.Errorf("publication revision is incomplete")
		}
	}
	old := m.items[i]
	next := old
	next.CurrentRevision = revision
	next.NodeCount = len(p.Nodes)
	generated := p.CreatedAt
	next.GeneratedAt = &generated
	next.Revision++
	m.items[i] = next
	if err := m.persist(); err != nil {
		m.items[i] = old
		return Subscription{}, err
	}
	return cloneItem(next, false), nil
}

// DeletePublication removes an old unpinned revision while holding the subscription lock.
func (m *Manager) DeletePublication(id, revision string) error {
	if !publicationIDRE.MatchString(revision) {
		return errors.New("invalid publication revision")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.findIndexLocked(id)
	if !ok {
		return os.ErrNotExist
	}
	if m.items[i].CurrentRevision == revision {
		return errors.New("current publication cannot be deleted")
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	pins, err := m.readPins()
	if err != nil {
		return err
	}
	if pins[id][revision] {
		return errors.New("pinned publication cannot be deleted")
	}
	if _, err := m.readPublication(id, revision); err != nil {
		return err
	}
	return m.store.Remove(filepath.Join("subscriptions", id, revision+".json"))
}

func (m *Manager) findIndexLocked(id string) (int, bool) {
	for i := range m.items {
		if m.items[i].ID == id {
			return i, true
		}
	}
	return -1, false
}
func (m *Manager) findItemLocked(id string) (Subscription, bool) {
	i, ok := m.findIndexLocked(id)
	if !ok {
		return Subscription{}, false
	}
	return m.items[i], true
}
func (m *Manager) readPublication(id, revision string) (Publication, error) {
	var p Publication
	if !publicationIDRE.MatchString(revision) {
		return p, errors.New("invalid publication revision")
	}
	err := m.store.ReadJSON(filepath.Join("subscriptions", id, revision+".json"), &p)
	if err != nil {
		return p, err
	}
	if p.ID != revision {
		return p, errors.New("publication identity mismatch")
	}
	return p, nil
}
func (m *Manager) readPins() (map[string]map[string]bool, error) {
	pins := map[string]map[string]bool{}
	err := m.store.ReadJSON("state/subscription-pins.json", &pins)
	if errors.Is(err, os.ErrNotExist) {
		return pins, nil
	}
	if err != nil {
		return nil, err
	}
	if pins == nil {
		return nil, errors.New("invalid publication pin state")
	}
	return pins, nil
}
