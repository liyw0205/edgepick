package subscription

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func newCacheTestManager(t *testing.T, results []model.Result, verify func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error) (*Manager, config.Config) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	m, err := Open(s, func(string, string) (model.Snapshot, error) {
		return model.Snapshot{RunID: "fixture", FinishedAt: time.Now().UTC(), SortMetric: "tcpMeanMs", Results: results}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Optimization.VerifyWSBeforePublish = true
	c.Edgetunnel.Host = "worker.example.test"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
	c.Edgetunnel.WSPath = "/ws"
	m.Verify = verify
	return m, c
}

func cacheTestResults() []model.Result {
	return []model.Result{
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 1},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.2"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 2},
	}
}

func TestAutomaticPublicationSharesOnlySameRoundVerdicts(t *testing.T) {
	var calls atomic.Int32
	m, c := newCacheTestManager(t, cacheTestResults(), func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
		calls.Add(1)
		return nil
	})
	if _, err := m.GenerateFromSaved(context.Background(), c, "official", false); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		ctx := WithVerificationRound(context.Background())
		for index, id := range []string{"official", "relay"} {
			item, err := m.Generate(ctx, c, id)
			if err != nil {
				t.Fatal(err)
			}
			report := item.GenerationReport
			if report.WSCached != 0 || report.WSRoundReused != index*2 || report.WSHandshakes != 2-index*2 || calls.Load() != int32(4+i*2) {
				t.Fatalf("generation mixed cached and fresh checks: calls=%d report=%+v", calls.Load(), report)
			}
		}
	}
}

func TestWSCacheReusesVerdictsUntilConfigOrRevisionChanges(t *testing.T) {
	var calls atomic.Int32
	m, c := newCacheTestManager(t, cacheTestResults(), func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
		calls.Add(1)
		return nil
	})
	first, err := m.GenerateFromSaved(context.Background(), c, "official", false)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || first.GenerationReport.WSCached != 0 || first.GenerationReport.WSAttempted != 2 {
		t.Fatalf("first generation: calls=%d report=%+v", calls.Load(), first.GenerationReport)
	}
	second, err := m.GenerateFromSaved(context.Background(), c, "official", false)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || second.GenerationReport.WSCached != 2 || second.GenerationReport.WSAttempted != 2 || second.GenerationReport.WSPassed != 2 {
		t.Fatalf("cached generation: calls=%d report=%+v", calls.Load(), second.GenerationReport)
	}
	forced, err := m.GenerateFromSaved(context.Background(), c, "official", true)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 4 || forced.GenerationReport.WSCached != 0 || forced.GenerationReport.WSAttempted != 2 {
		t.Fatalf("forced generation: calls=%d report=%+v", calls.Load(), forced.GenerationReport)
	}
	c.Edgetunnel.Host = "other.example.test"
	if _, err = m.GenerateFromSaved(context.Background(), c, "official", false); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 6 {
		t.Fatalf("host change reused old verdicts: calls=%d", calls.Load())
	}
	c.Edgetunnel.Host = "worker.example.test"
	c.Edgetunnel.WSPath = "/other"
	if _, err = m.GenerateFromSaved(context.Background(), c, "official", false); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 8 {
		t.Fatalf("path change reused old verdicts: calls=%d", calls.Load())
	}
	c.Edgetunnel.WSPath = "/ws"
	c.Revision++
	if _, err = m.GenerateFromSaved(context.Background(), c, "official", false); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 10 {
		t.Fatalf("config revision change reused old verdicts: calls=%d", calls.Load())
	}
}

func TestWSCacheHonorsSuccessAndFailureTTL(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	m, c := newCacheTestManager(t, cacheTestResults()[:1], func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
		calls.Add(1)
		return nil
	})
	m.wsCache.now = func() time.Time { return now }
	if _, err := m.GenerateFromSaved(context.Background(), c, "official", false); err != nil || calls.Load() != 1 {
		t.Fatalf("initial success: err=%v calls=%d", err, calls.Load())
	}
	now = now.Add(9 * time.Minute)
	if _, err := m.GenerateFromSaved(context.Background(), c, "official", false); err != nil || calls.Load() != 1 {
		t.Fatalf("success ttl did not hold: err=%v calls=%d", err, calls.Load())
	}
	now = now.Add(2 * time.Minute)
	if _, err := m.GenerateFromSaved(context.Background(), c, "official", false); err != nil || calls.Load() != 2 {
		t.Fatalf("success ttl did not expire: err=%v calls=%d", err, calls.Load())
	}

	fail := true
	failCalls := atomic.Int32{}
	fm, fc := newCacheTestManager(t, cacheTestResults()[:1], func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
		failCalls.Add(1)
		if fail {
			return errors.New("ws failed")
		}
		return nil
	})
	failNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fm.wsCache.now = func() time.Time { return failNow }
	if _, err := fm.GenerateFromSaved(context.Background(), fc, "official", false); err == nil {
		t.Fatal("expected failing WS publication")
	}
	if _, err := fm.GenerateFromSaved(context.Background(), fc, "official", false); err == nil {
		t.Fatal("expected cached failure publication")
	}
	if failCalls.Load() != 1 {
		t.Fatalf("failure was not cached: calls=%d", failCalls.Load())
	}
	failNow = failNow.Add(61 * time.Second)
	fail = false
	if _, err := fm.GenerateFromSaved(context.Background(), fc, "official", false); err != nil {
		t.Fatalf("failure ttl did not expire: %v", err)
	}
	if failCalls.Load() != 2 {
		t.Fatalf("failure retry calls=%d", failCalls.Load())
	}
}

func TestWSCacheCancellationNotReusedAndDoesNotBypassOrdering(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m, c := newCacheTestManager(t, cacheTestResults()[:1], func(ctx context.Context, _ model.Candidate, _ config.Optimization, _ config.Edgetunnel) error {
		if calls.Add(1) == 1 {
			cancel()
			return context.Canceled
		}
		return nil
	})
	if _, err := m.GenerateFromSaved(ctx, c, "official", false); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if _, err := m.GenerateFromSaved(context.Background(), c, "official", false); err != nil || calls.Load() != 2 {
		t.Fatalf("canceled verdict was cached: err=%v calls=%d", err, calls.Load())
	}

	// A cached low-ranked success must not replace a higher-ranked unverified candidate.
	ranked := cacheTestResults()
	rankCalls := atomic.Int32{}
	rm, rc := newCacheTestManager(t, ranked, func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
		rankCalls.Add(1)
		return nil
	})
	rc.Optimization.Workers = 1
	item := rm.List()[0]
	item.NodeLimit = 2
	if _, err := rm.Save(item, false); err != nil {
		t.Fatal(err)
	}
	rm.wsRevision = rc.Revision
	rm.wsCache.put(ranked[1], rc.Edgetunnel, nil, time.Now())
	pub, err := rm.GenerateFromSaved(context.Background(), rc, "official", false)
	if err != nil {
		t.Fatal(err)
	}
	nodes, _, err := rm.Nodes("official")
	if err != nil || len(nodes) != 2 || nodes[0].Address != "192.0.2.1" || nodes[1].Address != "192.0.2.2" || pub.GenerationReport.WSCached != 1 || rankCalls.Load() != 1 {
		t.Fatalf("cached ranking: nodes=%+v err=%v report=%+v calls=%d", nodes, err, pub.GenerationReport, rankCalls.Load())
	}
}

func TestWSCacheKeySeparatesEndpointAndTarget(t *testing.T) {
	r := cacheTestResults()[0]
	edge := config.Edgetunnel{Host: "worker.example.test", ServerName: "", WSPath: "/ws", UUID: "00000000-0000-4000-8000-000000000001"}
	base := wsCacheKey(r, edge)
	variants := []model.Result{r, r, r}
	variants[0].IP = netip.MustParseAddr("192.0.2.9")
	variants[1].Port = 8443
	variants[2].Scheme = "http"
	edges := []config.Edgetunnel{edge, edge, edge, edge}
	edges[0].Host = "other.example.test"
	edges[1].ServerName = "sni.example.test"
	edges[2].WSPath = "/other"
	edges[3].UUID = "00000000-0000-4000-8000-000000000002"
	for i, item := range variants {
		if got := wsCacheKey(item, edge); got == base {
			t.Fatalf("variant %d did not change endpoint key", i)
		}
	}
	for i, item := range edges {
		if got := wsCacheKey(r, item); got == base {
			t.Fatalf("variant %d did not change target key", i)
		}
	}
	edge.ServerName = edge.Host
	if got := wsCacheKey(r, edge); got != base {
		t.Fatal("default SNI and explicit host SNI produced different keys")
	}
	if wsCacheKey(r, edge, CacheNamespace("primary")) == wsCacheKey(r, edge, CacheNamespace("secondary")) {
		t.Fatal("distinct connection target IDs shared a cache key")
	}
}
