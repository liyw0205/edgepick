package app

import (
	"context"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/subscription"
)

func publicationFixture(t *testing.T) (*App, config.Config) {
	t.Helper()
	a, err := OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	c := a.Config()
	c.Optimization.Download.Enabled = false
	c.Optimization.VerifyWSBeforePublish = false
	c.Edgetunnel = config.Edgetunnel{Host: "worker.example.net", UUID: "12345678-1234-4234-8234-123456789abc", WSPath: "/ws"}
	c.Sources = []config.Source{{ID: "fixture", Name: "Fixture", Kind: "text", Content: "192.0.2.1:443", Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs = []string{"fixture"}
	c.Profiles["relay"] = p
	a.Jobs.Families = func() (bool, bool) { return true, true }
	a.Jobs.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
		return model.Result{Candidate: candidate, TCPMeanMs: 10, TraceVerified: true, Colo: "HKG"}, nil
	}
	return a, c
}

func waitPublicationJob(t *testing.T, a *App, id string) jobs.Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := a.Jobs.Get(id)
		if j.State != "running" {
			return j
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job did not finish")
	return jobs.Job{}
}

func TestPublishPartialPreservesPreviousAndContinuesThenRetries(t *testing.T) {
	a, c := publicationFixture(t)
	j, err := a.Jobs.Start(c, "relay", true)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitPublicationJob(t, a, j.ID); done.State != "succeeded" {
		t.Fatalf("initial publication: %+v", done)
	}
	old := a.Subscriptions.List()[1]
	oldContent, _, _, err := a.Subscriptions.Content(old, "vless")
	if err != nil {
		t.Fatal(err)
	}
	old.Family = "ipv6"
	if _, err = a.Subscriptions.Save(old, false); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Subscriptions.Save(subscription.Subscription{ID: "also-relay", Name: "Second", ProfileIDs: []string{"relay"}, Family: "ipv4", Scheme: "all", NodeLimit: 1}, true); err != nil {
		t.Fatal(err)
	}
	j, err = a.Jobs.Start(c, "relay", true)
	if err != nil {
		t.Fatal(err)
	}
	done := waitPublicationJob(t, a, j.ID)
	if done.State != "partial" || done.Error == "" || !done.ResultsSaved || done.ResultCount != 1 || done.Publication == nil || done.Publication.State != "partial" {
		t.Fatalf("expected saved results and partial publication: %+v", done)
	}
	items := done.Publication.Items
	if len(items) != 2 || items[0].State != "failed" || items[0].Error == "" || items[1].State != "succeeded" || items[1].PublicationID == "" {
		t.Fatalf("independent publications: %+v", items)
	}
	after := a.Subscriptions.List()
	content, _, _, err := a.Subscriptions.Content(after[1], "vless")
	if err != nil || after[1].CurrentRevision != old.CurrentRevision || string(content) != string(oldContent) || after[2].CurrentRevision != items[1].PublicationID {
		t.Fatalf("publication pointer/content changed incorrectly: %+v, %v", after, err)
	}
	snapshot, err := a.Jobs.Results("relay", "")
	if err != nil || snapshot.RunID != j.ID {
		t.Fatal("successful IP snapshot not preserved")
	}
	done.Publication.Items[0].State = "tampered"
	copy, _ := a.Jobs.Get(j.ID)
	if copy.Publication.Items[0].State != "failed" {
		t.Fatal("publication clone aliases manager state")
	}
	after[1].Family = "dual"
	if _, err = a.Subscriptions.Save(after[1], false); err != nil {
		t.Fatal(err)
	}
	j, err = a.Jobs.Start(c, "relay", true)
	if err != nil {
		t.Fatal(err)
	}
	if retry := waitPublicationJob(t, a, j.ID); retry.State != "succeeded" || retry.Publication.State != "succeeded" {
		t.Fatalf("retry: %+v", retry)
	}
}

func TestCancelDuringPublicationKeepsSavedIPsAndRecordsUnstartedItems(t *testing.T) {
	a, c := publicationFixture(t)
	if _, err := a.Subscriptions.Save(subscription.Subscription{ID: "second", Name: "Second", ProfileIDs: []string{"relay"}, Family: "dual", Scheme: "all", NodeLimit: 1}, true); err != nil {
		t.Fatal(err)
	}
	c.Optimization.VerifyWSBeforePublish = true
	entered := make(chan struct{})
	a.Subscriptions.Verify = func(ctx context.Context, _ model.Candidate, _ config.Optimization, _ config.Edgetunnel) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	}
	j, err := a.Jobs.Start(c, "relay", true)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("publication did not start")
	}
	if err := a.Jobs.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	done := waitPublicationJob(t, a, j.ID)
	if done.State != "cancelled" || !done.ResultsSaved || done.Publication.State != "cancelled" || done.Publication.Items[0].State != "cancelled" || done.Publication.Items[1].State != "not_run" {
		t.Fatalf("cancel outcome: %+v / %+v", done, done.Publication)
	}
	if _, err := a.Jobs.Results("relay", ""); err != nil {
		t.Fatal("cancel deleted saved IPs")
	}
}
