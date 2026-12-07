package retention_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/retention"
	"github.com/liyw0205/edgepick/internal/source"
	"github.com/liyw0205/edgepick/internal/subscription"
)

func TestRetentionPreviewProtectsPublishedAndRetestInputs(t *testing.T) {
	a, err := app.OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	old := time.Now().Add(-90 * 24 * time.Hour)
	ids := []string{}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("20260901T00000%d-aaaaaaaaaaaa", i)
		ids = append(ids, id)
		snapshot := model.Snapshot{RunID: id, ProfileID: "official", FinishedAt: old.Add(time.Duration(i) * time.Hour)}
		if i == 5 {
			snapshot.OriginRunID = ids[1]
		}
		if err = a.Store.WriteJSON("results/official/"+id+"/snapshot.json", snapshot); err != nil {
			t.Fatal(err)
		}
	}
	if err = a.Store.WriteJSON("state/official-current.json", map[string]string{"runId": ids[5]}); err != nil {
		t.Fatal(err)
	}
	subs := a.Subscriptions.Settings()
	subs[0].CurrentRevision = "20260901T020000-bbbbbbbbbbbb"
	if err = a.Store.WriteJSON("state/subscriptions.json", subs); err != nil {
		t.Fatal(err)
	}
	a.Subscriptions, err = subscription.Open(a.Store, a.Jobs.Results)
	if err != nil {
		t.Fatal(err)
	}
	a.Retention = retention.New(a.Store, a.Jobs, a.Subscriptions, a.Updater)
	a.Retention.Blocked = a.Maintenance
	publication := subscription.Publication{ID: subs[0].CurrentRevision, Sources: []subscription.SnapshotReference{{ProfileID: "official", RunID: ids[0]}}}
	if err = a.Store.WriteJSON("subscriptions/"+subs[0].ID+"/"+publication.ID+".json", publication); err != nil {
		t.Fatal(err)
	}
	c := a.Config()
	c.Retention = config.RetentionOptions{KeepRuns: 1, MinAgeDays: 30, SourceAgeDays: 1}
	a.Retention.CurrentConfig = nil
	stale := "sources/" + strings.Repeat("a", 64) + ".json"
	if err = a.Store.Write(stale, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(a.Store.Path(stale), old, old); err != nil {
		t.Fatal(err)
	}
	currentSource := source.Paths(c.Sources[0])[0]
	if err = a.Store.Write(currentSource, []byte("current")); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(a.Store.Path(currentSource), old, old); err != nil {
		t.Fatal(err)
	}
	preview, err := a.Retention.Preview(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Items) != 3 {
		t.Fatalf("unexpected preview %+v", preview.Items)
	}
	for _, item := range preview.Items {
		if item.ID == "result:official:"+ids[0] || item.ID == "result:official:"+ids[1] || item.ID == "result:official:"+ids[4] || item.ID == "result:official:"+ids[5] {
			t.Fatal("protected snapshot selected", item)
		}
	}
	release, _ := a.Coordinator.Work()
	if _, err = a.Retention.Apply(c, preview.Token); !errors.Is(err, maintenance.ErrBusy) {
		t.Fatal("cleanup overlapped reader", err)
	}
	release()
	if err = a.Store.Write(stale, []byte("changed size")); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Retention.Apply(c, preview.Token); !errors.Is(err, retention.ErrChanged) {
		t.Fatal("stale preview accepted", err)
	}
	preview, err = a.Retention.Preview(c)
	if err != nil {
		t.Fatal(err)
	}
	run, err := a.Retention.Apply(c, preview.Token)
	if err != nil || run.Removed != 2 {
		t.Fatal("apply", run, err)
	}
	for _, id := range []string{ids[0], ids[1], ids[4], ids[5]} {
		if _, err = os.Stat(filepath.Join(a.Store.Dir, "results", "official", id)); err != nil {
			t.Fatal("protected data deleted", id, err)
		}
	}
	if _, err = os.Stat(a.Store.Path(currentSource)); err != nil {
		t.Fatal("current cache removed", err)
	}
	last, err := a.Retention.LastRun()
	if err != nil || last.Removed != run.Removed {
		t.Fatal("retention result missing", err)
	}
}
