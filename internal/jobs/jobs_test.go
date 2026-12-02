package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestTaskSnapshotsConflictsAndFailurePreservation(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Families = func() (bool, bool) { return true, true }
	c := config.Default()
	c.Sources = []config.Source{{ID: "local", Name: "Local", Kind: "text", Content: "192.0.2.1:443\n192.0.2.1:8443\n192.0.2.2:443", Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs = []string{"local"}
	c.Profiles["relay"] = p
	gate := make(chan struct{})
	m.Probe = func(ctx context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		select {
		case <-ctx.Done():
			return model.Result{}, ctx.Err()
		case <-gate:
		}
		return model.Result{Candidate: c, TCPMeanMs: float64(c.Port), TraceVerified: true, Colo: "HKG"}, nil
	}
	j, err := m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Start(c, "relay"); !errors.Is(err, ErrBusy) {
		t.Fatal("concurrent task accepted")
	}
	close(gate)
	wait := func(id string) Job {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			j, _ := m.Get(id)
			if j.State != "running" {
				return j
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("job timed out")
		return Job{}
	}
	if finished := wait(j.ID); finished.State != "succeeded" || finished.ResultCount != 2 {
		t.Fatalf("task failed: %+v", finished)
	}
	snapshot, err := m.Results("relay", "")
	if err != nil || snapshot.RunID != j.ID || len(snapshot.Results) != 2 {
		t.Fatal("snapshot missing")
	}
	m.Probe = func(context.Context, model.Candidate, config.Optimization) (model.Result, error) {
		return model.Result{}, errors.New("failed")
	}
	failed, err := m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	if wait(failed.ID).State != "failed" {
		t.Fatal("failed probe succeeded")
	}
	previous, err := m.Results("relay", "")
	if err != nil || previous.RunID != snapshot.RunID {
		t.Fatal("failure overwrote previous results")
	}
	if _, err = m.Results("relay", "../../auth"); err == nil {
		t.Fatal("unsafe snapshot path accepted")
	}
}
