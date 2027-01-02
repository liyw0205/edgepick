package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/health"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/probe"
)

func healthFixture(t *testing.T) (*App, model.Snapshot) {
	t.Helper()
	a, err := OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	// These tests explicitly cover the compatibility fallback to optimizer
	// snapshots; published-node health has a separate integration test.
	a.Health.PublishedCandidates = nil
	snapshot := model.Snapshot{RunID: "20261201T010000-aaaaaaaaaaaa", ProfileID: "official", FinishedAt: time.Now(), SortMetric: "tcpMeanMs"}
	for _, ip := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
		snapshot.Results = append(snapshot.Results, model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(ip), Port: 443, Scheme: "https"}})
	}
	if err = a.Store.WriteJSON("results/official/"+snapshot.RunID+"/snapshot.json", snapshot); err != nil {
		t.Fatal(err)
	}
	if err = a.Store.WriteJSON("state/official-current.json", map[string]string{"runId": snapshot.RunID}); err != nil {
		t.Fatal(err)
	}
	return a, snapshot
}

func TestHealthCandidatesComeFromCurrentPublishedSubscription(t *testing.T) {
	a, err := OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Config()
	c.Edgetunnel.Host = "worker.example.test"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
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
	snapshot := model.Snapshot{
		RunID: "health-published", ProfileID: "official", FinishedAt: time.Now(), SortMetric: "tcpMeanMs",
		Results: []model.Result{{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.44"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 12, Colo: "HKG"}},
	}
	if err = a.Store.WriteJSON("results/official/health-published/snapshot.json", snapshot); err != nil {
		t.Fatal(err)
	}
	if err = a.Store.WriteJSON("state/official-current.json", map[string]string{"runId": snapshot.RunID}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Subscriptions.Generate(context.Background(), a.Config(), "official"); err != nil {
		t.Fatal(err)
	}
	candidates, err := a.Health.PublishedCandidates("official")
	if err != nil || len(candidates) != 1 || candidates[0].IP.String() != "192.0.2.44" || candidates[0].Scheme != "https" {
		t.Fatalf("health did not use published endpoints: %+v %v", candidates, err)
	}
}

func TestHealthFallbackExcludesFailedPublishedEndpoints(t *testing.T) {
	a, err := OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Config()
	c.Edgetunnel.Host = "worker.example.test"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
	c.Health = config.HealthOptions{MaxEndpoints: 3, TimeoutSeconds: 5, MinimumAvailablePercent: 100, ConsecutiveFailures: 1, FallbackEnabled: true}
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
	c = a.Config()
	snapshot := model.Snapshot{RunID: "fallback-candidates", ProfileID: "official", FinishedAt: time.Now(), SortMetric: "tcpMeanMs"}
	for index, rawIP := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
		ip := netip.MustParseAddr(rawIP)
		snapshot.Results = append(snapshot.Results, model.Result{Candidate: model.Candidate{IP: ip, Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: float64(index + 1), Colo: "HKG"})
	}
	if err = a.Store.WriteJSON("results/official/"+snapshot.RunID+"/snapshot.json", snapshot); err != nil {
		t.Fatal(err)
	}
	if err = a.Store.WriteJSON("results/official/"+snapshot.RunID+"/publication-candidates.json", snapshot.Results); err != nil {
		t.Fatal(err)
	}
	if err = a.Store.WriteJSON("state/official-current.json", map[string]string{"runId": snapshot.RunID}); err != nil {
		t.Fatal(err)
	}
	a.Subscriptions.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error { return nil }
	initial, err := a.Subscriptions.Generate(context.Background(), c, "official")
	if err != nil {
		t.Fatal(err)
	}
	a.Health.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
		if candidate.IP.String() == "192.0.2.2" {
			return model.Result{}, errors.New("fixture endpoint unavailable")
		}
		return model.Result{Candidate: candidate, TraceVerified: true}, nil
	}
	if _, err = a.Health.Start(c, "official"); err != nil {
		t.Fatal(err)
	}
	state := waitHealth(t, a)
	if state.State != "degraded" || state.FallbackStatus != "callback_completed_recovery_unverified" || len(state.FailedEndpoints) != 1 || !strings.Contains(state.FailedEndpoints[0], "192.0.2.2") {
		t.Fatalf("health fallback did not record the failed published endpoint: %+v", state)
	}
	current := a.Subscriptions.List()[0]
	if current.CurrentRevision == initial.CurrentRevision {
		t.Fatal("opt-in fallback did not publish a replacement subscription")
	}
	nodes, _, err := a.Subscriptions.Nodes("official")
	if err != nil || len(nodes) != 2 {
		t.Fatalf("fallback nodes = %d, err=%v", len(nodes), err)
	}
	for _, node := range nodes {
		if node.Address == "192.0.2.2" {
			t.Fatal("health fallback retained the endpoint that failed the completed check")
		}
	}
}

func waitHealth(t *testing.T, a *App) health.Summary {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		state := a.Health.States()["official"]
		if state.State != "running" {
			return state
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("health check did not finish")
	return health.Summary{}
}

func TestHealthBudgetDiagnosticsAndNoResultMutation(t *testing.T) {
	a, snapshot := healthFixture(t)
	var calls atomic.Int32
	a.Health.Probe = func(ctx context.Context, c model.Candidate, o config.Optimization) (model.Result, error) {
		calls.Add(1)
		if o.Samples != 1 || o.Workers > 2 || o.Download.Enabled {
			t.Error("unbounded health settings")
		}
		if c.IP.String() == "192.0.2.2" {
			return model.Result{}, &probe.Failure{Kind: "tls"}
		}
		return model.Result{Candidate: c}, nil
	}
	c := a.Config()
	c.Health = config.HealthOptions{MaxEndpoints: 2, TimeoutSeconds: 2}
	c.Optimization.Download.Enabled = true
	if _, err := a.Health.Start(c, "official"); err != nil {
		t.Fatal(err)
	}
	state := waitHealth(t, a)
	if calls.Load() != 2 || state.State != "succeeded" || state.Passed != 1 || state.Failed != 1 || state.Total != 2 || state.AvailabilityPercent != 50 || state.Diagnostics.Failures["tls"] != 1 {
		t.Fatalf("summary: %+v", state)
	}
	current, err := a.Jobs.Results("official", "")
	if err != nil || current.RunID != snapshot.RunID || len(current.Results) != 3 || len(a.Jobs.List()) != 0 {
		t.Fatal("health mutated optimization history")
	}
	reopened, err := health.Open(a.Store, a.Jobs, &a.Coordinator)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.States()["official"].ID != state.ID {
		t.Fatal("summary not persisted")
	}
	copy := a.Health.States()
	copy["official"].Diagnostics.Failures["tls"] = 999
	if a.Health.States()["official"].Diagnostics.Failures["tls"] != 1 {
		t.Fatal("summary aliases mutable state")
	}
}

func TestHealthCancellationExcludesMaintenanceAndRetainsLastSuccess(t *testing.T) {
	a, _ := healthFixture(t)
	a.Health.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		return model.Result{Candidate: c}, nil
	}
	c := a.Config()
	c.Health.MaxEndpoints = 1
	if _, err := a.Health.Start(c, "official"); err != nil {
		t.Fatal(err)
	}
	success := waitHealth(t, a)
	if success.LastSuccessAt == nil {
		t.Fatal("success time missing")
	}
	entered := make(chan struct{})
	a.Health.Probe = func(ctx context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		close(entered)
		<-ctx.Done()
		return model.Result{}, ctx.Err()
	}
	if _, err := a.Health.Start(c, "official"); err != nil {
		t.Fatal(err)
	}
	<-entered
	if _, err := a.Coordinator.Start("cleanup"); !errors.Is(err, maintenance.ErrBusy) {
		t.Fatal("cleanup overlaps health", err)
	}
	a.Health.Cancel()
	cancelled := waitHealth(t, a)
	if cancelled.State != "cancelled" || cancelled.LastSuccessAt == nil || !cancelled.LastSuccessAt.Equal(*success.LastSuccessAt) {
		t.Fatal("cancelled summary", cancelled)
	}
}

func TestMaintenanceDefaultsAndScheduledHealthDeduplication(t *testing.T) {
	a, _ := healthFixture(t)
	var calls atomic.Int32
	a.Health.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		calls.Add(1)
		return model.Result{Candidate: c}, nil
	}
	a.MaintenanceTick(time.Now())
	if len(a.Health.States()) != 0 || calls.Load() != 0 {
		t.Fatal("default maintenance started probes")
	}
	c := a.Config()
	_, _, err := a.PatchConfig(map[string]any{"revision": float64(c.Revision), "health": map[string]any{"enabled": true, "maxEndpoints": 1, "intervalMinutes": 5}})
	if err != nil {
		t.Fatal(err)
	}
	a.MaintenanceTick(time.Now())
	waitHealth(t, a)
	a.MaintenanceTick(time.Now())
	if calls.Load() != 1 {
		t.Fatal("scheduled health duplicated", calls.Load())
	}
}

func TestHealthDeadlineAndSummaryWriteFailure(t *testing.T) {
	a, _ := healthFixture(t)
	a.Health.Probe = func(ctx context.Context, _ model.Candidate, _ config.Optimization) (model.Result, error) {
		<-ctx.Done()
		return model.Result{}, ctx.Err()
	}
	c := a.Config()
	c.Health.MaxEndpoints = 3
	c.Health.TimeoutSeconds = 1
	if _, err := a.Health.Start(c, "official"); err != nil {
		t.Fatal(err)
	}
	state := waitHealth(t, a)
	if state.State != "timed_out" || state.Total != 3 || state.Unfinished < 1 || state.LastSuccessAt != nil {
		t.Fatal("budget result", state)
	}
	if err := a.Store.Remove("state/health.json"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(a.Store.Path("state/health.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Health.Start(c, "official"); err == nil {
		t.Fatal("unsaved check started")
	}
	if a.Health.States()["official"].ID != state.ID {
		t.Fatal("failed write replaced previous summary")
	}
	release, err := a.Coordinator.Start("restart")
	if err != nil {
		t.Fatal("failed check leaked lease", err)
	}
	release()
}

func TestAutomaticRetentionRunsHourlyAndPreservesPolicyAcrossReopen(t *testing.T) {
	a, _ := healthFixture(t)
	_, _, err := a.PatchConfig(map[string]any{"revision": float64(1), "retention": map[string]any{"enabled": true, "keepRuns": 1, "minAgeDays": 1}})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	for _, id := range []string{"20260901T010000-bbbbbbbbbbbb", "20260901T020000-cccccccccccc"} {
		snapshot := model.Snapshot{RunID: id, ProfileID: "official", FinishedAt: old}
		if err = a.Store.WriteJSON("results/official/"+id+"/snapshot.json", snapshot); err != nil {
			t.Fatal(err)
		}
	}
	a.MaintenanceTick(time.Now())
	last, err := a.Retention.LastRun()
	if err != nil || last.Removed != 1 {
		t.Fatal("automatic retention", last, err)
	}
	a.MaintenanceTick(time.Now())
	same, _ := a.Retention.LastRun()
	if !last.CheckedAt.Equal(same.CheckedAt) {
		t.Fatal("cleanup repeated within hour")
	}
	loaded, err := config.Load(a.Store)
	if err != nil || !loaded.Retention.Enabled || loaded.Retention.KeepRuns != 1 {
		t.Fatal("policy not persisted", err)
	}
}
