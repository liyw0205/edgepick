package retention_test

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/retention"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
	"github.com/liyw0205/edgepick/internal/updater"
)

func TestHistoryListsOnlyUnreferencedArtifacts(t *testing.T) {
	dir := t.TempDir()
	currentRun := "20261206T010000-aaaaaaaaaaaa"
	currentRelayRun := "20261206T010000-bbbbbbbbbbbb"
	oldRun := "20261205T010000-bbbbbbbbbbbb"
	currentPublication := "20261206T020000-cccccccccccc"
	oldPublication := "20261205T020000-dddddddddddd"
	orphanPublication := "20261204T020000-eeeeeeeeeeee"
	currentUpdate := "eeeeeeeeeeeeeeeeeeeeeeee"
	oldUpdate := "ffffffffffffffffffffffff"

	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	items := []subscription.Subscription{
		{ID: "official", Name: "official", NameTemplate: subscription.DefaultNameTemplate, ProfileIDs: []string{"official"}, Family: "dual", Scheme: "all", NodeLimit: 50, Revision: 1, CurrentRevision: currentPublication, Key: store.Secret()},
		{ID: "relay", Name: "relay", NameTemplate: subscription.DefaultNameTemplate, ProfileIDs: []string{"relay"}, Family: "dual", Scheme: "all", NodeLimit: 50, Revision: 1, Key: store.Secret()},
	}
	if err := s.WriteJSON("state/subscriptions.json", items); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteJSON("updates/state.json", updater.State{ID: currentUpdate, Phase: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write("backups/keep.zip", []byte("configuration backup")); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := app.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	result := func(profile, id string) model.Snapshot {
		return model.Snapshot{RunID: id, ProfileID: profile, FinishedAt: time.Date(2026, 12, 5, 1, 0, 0, 0, time.UTC), Results: []model.Result{{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}}}}
	}
	for _, snapshot := range []model.Snapshot{result("official", currentRun), result("official", oldRun), result("relay", currentRelayRun), result("relay", "20261205T030000-123456789abc")} {
		if err := a.Store.WriteJSON(filepath.Join("results", snapshot.ProfileID, snapshot.RunID, "snapshot.json"), snapshot); err != nil {
			t.Fatal(err)
		}
	}
	for profile, id := range map[string]string{"official": currentRun, "relay": currentRelayRun} {
		if err := a.Store.WriteJSON("state/"+profile+"-current.json", map[string]string{"runId": id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		subscriptionID string
		publication    subscription.Publication
	}{{"official", subscription.Publication{ID: currentPublication, CreatedAt: time.Now().UTC()}}, {"official", subscription.Publication{ID: oldPublication, CreatedAt: time.Now().Add(-time.Hour).UTC()}}, {"removed", subscription.Publication{ID: orphanPublication, CreatedAt: time.Now().Add(-2 * time.Hour).UTC()}}} {
		if err := a.Store.WriteJSON(filepath.Join("subscriptions", item.subscriptionID, item.publication.ID+".json"), item.publication); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{currentUpdate, oldUpdate} {
		if err := a.Store.Write(filepath.Join("updates", id, "artifact.zip"), []byte(id)); err != nil {
			t.Fatal(err)
		}
	}

	m := retention.New(a.Store, a.Jobs, a.Subscriptions, a.Updater)
	got, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"result:official:" + oldRun:                 true,
		"result:relay:20261205T030000-123456789abc": true,
		"subscription:official:" + oldPublication:   true,
		"subscription:removed:" + orphanPublication: true,
		"update:" + currentUpdate:                   true,
		"update:" + oldUpdate:                       true,
	}
	if len(got) != len(want) {
		t.Fatalf("listed %d entries, want %d: %+v", len(got), len(want), got)
	}
	for _, item := range got {
		if !want[item.ID] || item.Bytes <= 0 {
			t.Fatalf("unexpected history item: %+v", item)
		}
		delete(want, item.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing history items: %v", want)
	}

	for _, protected := range []string{"result:official:" + currentRun, "subscription:official:" + currentPublication} {
		if err := m.Delete(protected); !errors.Is(err, retention.ErrChanged) {
			t.Fatalf("protected item %q deletion error = %v", protected, err)
		}
	}
	if err := m.Delete("update:" + currentUpdate); err != nil {
		t.Fatalf("finished update cleanup failed: %v", err)
	}
	if err := m.Delete("result:official:" + oldRun); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Store.Path(filepath.Join("results", "official", oldRun))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old snapshot was not removed: %v", err)
	}
	if _, err := os.Stat(a.Store.Path("backups/keep.zip")); err != nil {
		t.Fatalf("configuration backup was touched: %v", err)
	}
}

func TestHistorySkipsProfileWhenCurrentPointerCannotBeRead(t *testing.T) {
	for _, test := range []struct {
		name         string
		writePointer bool
		currentRunID string
	}{
		{name: "missing pointer"},
		{name: "mismatched snapshot identity", writePointer: true, currentRunID: "20261204T010000-cccccccccccc"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, err := app.Open(t.TempDir(), "test")
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()

			oldID := "20261205T010000-bbbbbbbbbbbb"
			if err := a.Store.WriteJSON(filepath.Join("results", "official", oldID, "snapshot.json"), model.Snapshot{RunID: oldID, ProfileID: "official", FinishedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			if test.writePointer {
				if err := a.Store.WriteJSON("state/official-current.json", map[string]string{"runId": test.currentRunID}); err != nil {
					t.Fatal(err)
				}
				if err := a.Store.WriteJSON(filepath.Join("results", "official", test.currentRunID, "snapshot.json"), model.Snapshot{RunID: oldID, ProfileID: "official", FinishedAt: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			}

			items, err := retention.New(a.Store, a.Jobs, a.Subscriptions, a.Updater).List()
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range items {
				if item.ProfileID == "official" {
					t.Fatalf("listed official snapshot without a trustworthy current pointer: %+v", item)
				}
			}
		})
	}
}

func TestHistoryProtectsBusyUpdateAndListsFinishedUpdate(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	activeID := "aaaaaaaaaaaaaaaaaaaaaaaa"
	finishedID := "bbbbbbbbbbbbbbbbbbbbbbbb"
	if err := s.WriteJSON("updates/state.json", updater.State{ID: activeID, Phase: "restarting", ChangedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{activeID, finishedID} {
		if err := s.Write(filepath.Join("updates", id, "artifact.zip"), []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := app.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	items, err := retention.New(a.Store, a.Jobs, a.Subscriptions, a.Updater).List()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, item := range items {
		got[item.ID] = true
	}
	if got["update:"+activeID] {
		t.Fatal("busy update was listed for deletion")
	}
	if !got["update:"+finishedID] {
		t.Fatal("finished update directory was not listed")
	}
}

func TestHistoryDeleteRevalidatesItemIDs(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	m := retention.New(a.Store, a.Jobs, a.Subscriptions, a.Updater)
	if err := m.Delete("../../config.json"); !errors.Is(err, retention.ErrChanged) {
		t.Fatalf("unsafe item ID was accepted: %v", err)
	}
	if err := m.Delete(fmt.Sprintf("update:%s", "0123456789abcdef01234567")); !errors.Is(err, retention.ErrChanged) {
		t.Fatalf("unknown item ID was accepted: %v", err)
	}
}
