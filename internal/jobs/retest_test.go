package jobs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func awaitRetest(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		job, _ := m.Get(id)
		if job.State != "running" {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("retest did not finish")
	return Job{}
}

func TestRetestFixedSelectionOriginAndFailurePreservation(t *testing.T) {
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
	var sourceReads, probes atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sourceReads.Add(1); w.WriteHeader(500) }))
	defer server.Close()
	m.Fetcher.Client = server.Client()
	c := config.Default()
	c.Optimization.Download.Enabled = false
	c.Optimization.Workers = 1
	c.Optimization.CandidateLimitPerFamily = 1
	c.Sources = []config.Source{{ID: "fixture", Kind: "text", URL: server.URL, Enabled: true}}
	p := c.Profiles["relay"]
	p.Family = "dual"
	p.SourceIDs = []string{"fixture"}
	c.Profiles["relay"] = p
	rows := []model.Result{
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https", SourceIDs: []string{"fixture"}}},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 8443, Scheme: "https"}},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::1"), Port: 443, Scheme: "https"}},
	}
	original := model.Snapshot{RunID: "original", ProfileID: "relay", Results: rows}
	if err = s.WriteJSON("results/relay/original/snapshot.json", original); err != nil {
		t.Fatal(err)
	}
	if err = s.WriteJSON("state/relay-current.json", map[string]string{"runId": "original"}); err != nil {
		t.Fatal(err)
	}
	m.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		probes.Add(1)
		return model.Result{Candidate: c, Colo: "HKG", TCPMeanMs: float64(c.Port), TraceVerified: true}, nil
	}
	keys := []string{rows[0].Key(), rows[1].Key(), rows[2].Key()}
	j, err := m.StartRetest(c, "relay", "original", keys, false)
	if err != nil {
		t.Fatal(err)
	}
	finished := awaitRetest(t, m, j.ID)
	if finished.State != "succeeded" || finished.OriginRunID != "original" || finished.Counts.Candidates != 3 || finished.Counts.SourcesSelected != 0 || finished.Counts.Filtered != 1 || sourceReads.Load() != 0 || probes.Load() != 3 {
		t.Fatalf("invalid retest: %+v reads=%d probes=%d", finished, sourceReads.Load(), probes.Load())
	}
	snapshot, err := m.Results("relay", "")
	if err != nil || snapshot.OriginRunID != "original" || len(snapshot.Results) != 2 || len(snapshot.SourceReports) != 0 {
		t.Fatalf("retest snapshot: %+v %v", snapshot, err)
	}
	p.MaxLatencyMs = 1
	c.Profiles["relay"] = p
	j, err = m.StartRetest(c, "relay", "original", keys, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := awaitRetest(t, m, j.ID); got.State != "failed" || got.Counts.QualityFiltered != 3 {
		t.Fatalf("zero eligible retest: %+v", got)
	}
	current, _ := m.Results("relay", "")
	if current.RunID != snapshot.RunID {
		t.Fatal("failed retest replaced pointer")
	}
	history, _ := m.Results("relay", "original")
	if len(history.Results) != 3 {
		t.Fatal("original snapshot changed")
	}
	for _, bad := range [][]string{nil, {keys[0], keys[0]}, {"https://192.0.2.99:443"}, make([]string, 1001)} {
		if _, err = m.StartRetest(c, "relay", "original", bad, false); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
	if _, err = m.StartRetest(c, "relay", "../original", keys, false); err == nil {
		t.Fatal("invalid run accepted")
	}
	p.Family = "ipv4"
	c.Profiles["relay"] = p
	if _, err = m.StartRetest(c, "relay", "original", keys, false); err == nil {
		t.Fatal("profile mismatch ignored")
	}
}

func TestRetestCancelKeepsCurrent(t *testing.T) {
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
	row := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}}
	if err = s.WriteJSON("results/relay/original/snapshot.json", model.Snapshot{RunID: "original", Results: []model.Result{row}}); err != nil {
		t.Fatal(err)
	}
	if err = s.WriteJSON("state/relay-current.json", map[string]string{"runId": "original"}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	m.Probe = func(ctx context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		close(started)
		<-ctx.Done()
		return model.Result{Candidate: c}, ctx.Err()
	}
	j, err := m.StartRetest(config.Default(), "relay", "original", []string{row.Key()}, false)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err = m.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	if got := awaitRetest(t, m, j.ID); got.State != "cancelled" || got.Counts.ProbeCancelled != 1 {
		t.Fatalf("cancel: %+v", got)
	}
	current, _ := m.Results("relay", "")
	if current.RunID != "original" {
		t.Fatal("cancel replaced pointer")
	}
}
