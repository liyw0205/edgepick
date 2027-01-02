package subscription

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
)

func historyFixture(t *testing.T) (*Manager, string, string) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	m, err := Open(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := "official"
	current := "20270101T010101-aaaaaaaaaaaa"
	old := "20270101T010102-bbbbbbbbbbbb"
	for _, rev := range []string{current, old} {
		p := Publication{ID: rev, CreatedAt: time.Now().UTC(), SubscriptionRevision: 1, Nodes: []Node{{Name: "n"}}, Files: map[string][]byte{"vless": []byte("x"), "v2ray": []byte("x"), "clash": []byte("x"), "singbox": []byte("x")}}
		if err := s.WriteJSON(filepath.Join("subscriptions", id, rev+".json"), p); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	m.items[0].CurrentRevision = current
	m.items[0].Revision = 2
	if err := m.persist(); err != nil {
		t.Fatal(err)
	}
	m.mu.Unlock()
	return m, current, old
}
func TestPublicationHistoryPinRollbackAndDelete(t *testing.T) {
	m, current, old := historyFixture(t)
	versions, err := m.ListPublications("official")
	if err != nil || len(versions) != 2 {
		t.Fatalf("list: %v %v", versions, err)
	}
	if err := m.PinPublication("official", old, true); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePublication("official", old); err == nil {
		t.Fatal("deleted pinned revision")
	}
	rolled, err := m.RollbackPublication("official", old)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	key := m.items[0].Key
	m.mu.Unlock()
	if rolled.CurrentRevision != old || rolled.Key != "" || key == "" {
		t.Fatal("rollback pointer invalid or key leaked/lost")
	}
	if err := m.DeletePublication("official", old); err == nil {
		t.Fatal("deleted current revision")
	}
	if err := m.PinPublication("official", old, false); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePublication("official", current); err != nil {
		t.Fatal(err)
	}
}
func TestRollbackRejectsMissingCorruptAndStaleWithoutPointerChange(t *testing.T) {
	m, current, old := historyFixture(t)
	missing := "20270101T010103-cccccccccccc"
	if _, err := m.RollbackPublication("official", missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	// Corrupt target identity.
	p := Publication{ID: "wrong", Nodes: []Node{{Name: "n"}}, Files: map[string][]byte{"vless": []byte("x"), "v2ray": []byte("x"), "clash": []byte("x"), "singbox": []byte("x")}}
	if err := m.store.WriteJSON(filepath.Join("subscriptions", "official", old+".json"), p); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RollbackPublication("official", old); err == nil {
		t.Fatal("accepted corrupt revision")
	}
	m.mu.Lock()
	got := m.items[0].CurrentRevision
	m.mu.Unlock()
	if got != current {
		t.Fatalf("pointer changed: %s", got)
	}
}
func TestRollbackWriteFailurePreservesPointerAndKey(t *testing.T) {
	m, current, old := historyFixture(t)
	path := m.store.Path("state/subscriptions.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RollbackPublication("official", old); err == nil {
		t.Fatal("expected persistence failure")
	}
	m.mu.Lock()
	got, key := m.items[0].CurrentRevision, m.items[0].Key
	m.mu.Unlock()
	if got != current || key == "" {
		t.Fatal("failed write changed pointer or key")
	}
}
func TestConcurrentPinAndDeleteAreSerialized(t *testing.T) {
	m, _, old := historyFixture(t)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); <-start; _ = m.PinPublication("official", old, true) }()
	go func() { defer wg.Done(); <-start; _ = m.DeletePublication("official", old) }()
	close(start)
	wg.Wait()
	_, err := m.readPublication("official", old)
	versions, listErr := m.ListPublications("official")
	if listErr != nil {
		t.Fatal(listErr)
	}
	pinned := false
	for _, v := range versions {
		if v.ID == old {
			pinned = v.Pinned
		}
	}
	if err == nil && !pinned {
		t.Fatal("revision remains unpinned after serialized operations")
	}
}
