package updater

import (
	"fmt"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
)

func TestHistoryPreservesLegacyAndBoundedRecords(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	legacy := State{ID: "legacy", Version: "v0.2.0", Phase: "rolled_back", Error: "legacy restore result", StartedAt: time.Now().Add(-time.Hour)}
	if err := s.WriteJSON("updates/state.json", legacy); err != nil {
		t.Fatal(err)
	}
	m, err := Open(s, "v0.1.0", "linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := s.Read("updates/state.json", 1<<20)
	items, err := m.History()
	if err != nil || len(items) != 1 || items[0].Error != legacy.Error {
		t.Fatalf("legacy history: %+v %v", items, err)
	}
	after, _ := s.Read("updates/state.json", 1<<20)
	if string(before) != string(after) {
		t.Fatal("history read rewrote recovery journal")
	}
	m.Begin = func() error { return fmt.Errorf("fixture failure") }
	for n := 0; n < 55; n++ {
		if _, err = m.Install("v0.3.0"); err == nil {
			t.Fatal("fixture failure not returned")
		}
	}
	items, err = m.History()
	if err != nil || len(items) != 50 || items[0].Phase != "failed" {
		t.Fatalf("history: %d %v", len(items), err)
	}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.ID] || item.Version != "v0.3.0" || item.PreviousVersion != "v0.1.0" {
			t.Fatal("incorrect history", item)
		}
		seen[item.ID] = true
	}
	m.Close()
	reopened, err := Open(s, "v0.1.0", "linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	restored, err := reopened.History()
	if err != nil || len(restored) != 50 || restored[0].ID != items[0].ID {
		t.Fatal("history lost across restart", err)
	}
}

func TestCorruptHistoryDoesNotDiscardCurrentState(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, _ := Open(s, "v0.1.0", "linux-amd64")
	m.state = State{ID: "old", Phase: "failed", Error: "original"}
	if err = m.persist(); err != nil {
		t.Fatal(err)
	}
	if err = s.Write("updates/history.json", []byte("invalid")); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Install("v0.2.0"); err == nil {
		t.Fatal("corrupt history was overwritten")
	}
	if m.State().ID != "old" || m.State().Error != "original" {
		t.Fatal("recovery state lost")
	}
}
