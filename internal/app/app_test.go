package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/scheduler"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestOpenIdleDoesNotRunOverdueSchedules(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	for i := range c.Sources {
		c.Sources[i].Enabled = false
	}
	if err := s.WriteJSON("config.json", c); err != nil {
		t.Fatal(err)
	}
	items := []scheduler.Schedule{{ID: "overdue", Name: "overdue", Enabled: true, ProfileID: "official", Kind: "interval", IntervalMinutes: 1, Timezone: "UTC", Revision: 1, NextAt: time.Now().Add(-time.Hour)}}
	if err := s.WriteJSON("state/schedules.json", items); err != nil {
		t.Fatal(err)
	}
	s.Close()
	a, err := OpenIdle(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, _, err := a.PatchConfig(map[string]any{"revision": float64(1), "server": map[string]any{"port": 19200}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	item := a.Scheduler.List()[0]
	if item.LastAt != nil || !item.NextAt.Equal(items[0].NextAt) || a.Jobs.Active() != "" {
		t.Fatal("opening configuration ran an overdue schedule")
	}
}

func TestRegionLimitPatchValidationAndPersistence(t *testing.T) {
	dir := t.TempDir()
	a, err := OpenIdle(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, value := range []float64{0, 5, 10} {
		revision := a.Config().Revision
		next, restart, err := a.PatchConfig(map[string]any{"revision": float64(revision), "optimization": map[string]any{"perRegionLimit": value}})
		if err != nil || restart || next.Optimization.PerRegionLimit != int(value) {
			t.Fatalf("patch: %v %v %+v", err, restart, next.Optimization)
		}
		loaded, err := config.Load(a.Store)
		if err != nil || loaded.Optimization.PerRegionLimit != int(value) || loaded.Optimization.TopN != 100 {
			t.Fatal("patch lost region limit or unrelated options")
		}
	}
	for _, value := range []float64{-1, 1001, 1.5} {
		revision := a.Config().Revision
		_, _, err := a.PatchConfig(map[string]any{"revision": float64(revision), "optimization": map[string]any{"perRegionLimit": value}})
		if err == nil || a.Config().Revision != revision || a.Config().Optimization.PerRegionLimit != 10 {
			t.Fatal("invalid patch accepted or changed configuration")
		}
	}
}

func TestPublicConfigRedactsSourcesAndPatchPreservesContent(t *testing.T) {
	a, err := Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Config()
	c.Sources = append(c.Sources, config.Source{ID: "local", Name: "local", Kind: "text", Content: "192.0.2.1:443", Enabled: true})
	p := c.Profiles["relay"]
	p.SourceIDs = append(p.SourceIDs, "local")
	c.Profiles["relay"] = p
	b, _ := json.Marshal(c)
	var patch map[string]any
	_ = json.Unmarshal(b, &patch)
	if _, _, err = a.PatchConfig(patch); err != nil {
		t.Fatal(err)
	}
	public, _ := json.Marshal(a.PublicConfig())
	if strings.Contains(string(public), "192.0.2.1") {
		t.Fatal("inline source contents leaked through public config")
	}
	var roundTrip map[string]any
	_ = json.Unmarshal(public, &roundTrip)
	if _, _, err = a.PatchConfig(roundTrip); err != nil {
		t.Fatal(err)
	}
	for _, s := range a.Config().Sources {
		if s.ID == "local" && s.Content != "192.0.2.1:443" {
			t.Fatalf("source content lost on unrelated config patch: %q", s.Content)
		}
	}
}

func TestPublicConfigRedactsTargetUUIDAndPatchPreservesIt(t *testing.T) {
	a, err := OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Config()
	const secretUUID = "00000000-0000-4000-8000-000000000001"
	c.Targets = []config.ConnectionTarget{{ID: "secondary", Name: "Secondary", Edgetunnel: config.Edgetunnel{Host: "secondary.example.com", UUID: secretUUID, WSPath: "/ws"}}}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var patch map[string]any
	if err = json.Unmarshal(b, &patch); err != nil {
		t.Fatal(err)
	}
	if _, _, err = a.PatchConfig(patch); err != nil {
		t.Fatal(err)
	}
	public := a.PublicConfig()
	data, _ := json.Marshal(public)
	if strings.Contains(string(data), secretUUID) {
		t.Fatal("target UUID leaked through public config")
	}
	targets, ok := public["targets"].([]any)
	if !ok || len(targets) != 1 || targets[0].(map[string]any)["uuidConfigured"] != true {
		t.Fatalf("target configured flag missing: %#v", public["targets"])
	}
	if _, _, err = a.PatchConfig(public); err != nil {
		t.Fatal(err)
	}
	if got := a.Config().Targets[0].UUID; got != secretUUID {
		t.Fatal("round-trip patch erased the configured target UUID")
	}
	item := a.Subscriptions.List()[0]
	item.TargetID = "secondary"
	if _, err = a.Subscriptions.Save(item, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err = a.PatchConfig(map[string]any{"revision": float64(a.Config().Revision), "targets": []any{}}); err == nil {
		t.Fatal("removed a connection target still used by a subscription")
	}
}
