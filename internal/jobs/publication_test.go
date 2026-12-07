package jobs

import (
	"testing"

	"github.com/liyw0205/edgepick/internal/store"
)

func TestPublicationRecoveryAndLegacyTasks(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before := []Job{
		{ID: "old", State: "succeeded", PublishSubscriptions: true},
		{ID: "new", State: "running", PublishSubscriptions: true, ResultsSaved: true, ResultCount: 2, Publication: &Publication{State: "running", Items: []PublicationItem{
			{SubscriptionID: "done", State: "succeeded", PublicationID: "revision"},
			{SubscriptionID: "active", State: "running"},
			{SubscriptionID: "next", State: "pending"},
		}}},
	}
	if err = s.WriteJSON("state/jobs.json", before); err != nil {
		t.Fatal(err)
	}
	m, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	old, _ := m.Get("old")
	if old.State != "succeeded" || old.Publication != nil {
		t.Fatal("legacy publication outcome was invented")
	}
	j, _ := m.Get("new")
	if j.State != "interrupted" || !j.ResultsSaved || j.ResultCount != 2 || j.Publication.State != "interrupted" || j.Publication.Items[0].State != "succeeded" || j.Publication.Items[1].State != "interrupted" || j.Publication.Items[2].State != "not_run" {
		t.Fatalf("interrupted publication: %+v / %+v", j, j.Publication)
	}
	var persisted []Job
	if err = s.ReadJSON("state/jobs.json", &persisted); err != nil || persisted[1].State != "interrupted" {
		t.Fatal("recovery state not persisted")
	}
}
