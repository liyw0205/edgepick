package retention

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
)

func TestDeletePublicationHonorsPinnedAndCurrent(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	subs, err := subscription.Open(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, current, old, spare := "official", "20270101T010101-aaaaaaaaaaaa", "20270101T010102-bbbbbbbbbbbb", "20270101T010103-cccccccccccc"
	for _, rev := range []string{current, old, spare} {
		p := subscription.Publication{ID: rev, CreatedAt: time.Now().UTC(), Nodes: []subscription.Node{{Name: "x"}}, Files: map[string][]byte{"vless": []byte("x"), "v2ray": []byte("x"), "clash": []byte("x"), "singbox": []byte("x")}}
		if err := s.WriteJSON(filepath.Join("subscriptions", id, rev+".json"), p); err != nil {
			t.Fatal(err)
		}
	}
	subs.Maintenance = &maintenance.Coordinator{}
	m := &Manager{subscriptions: subs, Maintenance: &maintenance.Coordinator{}}
	if _, err := subs.RollbackPublication(id, current); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePublication(id, current); err == nil {
		t.Fatal("deleted current revision")
	}
	if err := subs.PinPublication(id, old, true); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePublication(id, old); err == nil {
		t.Fatal("deleted pinned revision")
	}
	if err := m.DeletePublication(id, spare); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path(filepath.Join("subscriptions", id, spare+".json"))); !os.IsNotExist(err) {
		t.Fatalf("old revision remains: %v", err)
	}
}

func TestDeletePublicationHonorsMaintenanceLock(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	subs, err := subscription.Open(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	coord := &maintenance.Coordinator{}
	m := &Manager{subscriptions: subs, Maintenance: coord}
	release, err := coord.Start("test")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := m.DeletePublication("official", "20270101T010101-aaaaaaaaaaaa"); err != maintenance.ErrBusy {
		t.Fatalf("expected busy, got %v", err)
	}
}
