package risk

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/maintenance"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func riskFixture(t *testing.T) (*Manager, *store.Store, config.Config, []string) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	j, err := jobs.Open(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(j.Close)
	c := config.Default()
	c.Edgetunnel.Host = "worker.example.com"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
	var rows []model.Result
	var keys []string
	for _, ip := range []string{"192.0.2.1", "192.0.2.2"} {
		r := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(ip), Port: 443, Scheme: "https"}, TraceVerified: true}
		rows = append(rows, r)
		keys = append(keys, r.Key())
	}
	if err = s.WriteJSON("results/official/original/snapshot.json", model.Snapshot{RunID: "original", ProfileID: "official", Results: rows}); err != nil {
		t.Fatal(err)
	}
	m, err := Open(s, j, &maintenance.Coordinator{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.Check = func(context.Context) error { return nil }
	m.interval = time.Millisecond
	return m, s, c, keys
}
func awaitTask(t *testing.T, m *Manager) Task {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items := m.Tasks()
		if len(items) > 0 && items[0].State != "running" {
			return items[0]
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("risk task did not finish")
	return Task{}
}

func TestRiskCacheIdentityAndResumePreserveSuccess(t *testing.T) {
	m, s, c, keys := riskFixture(t)
	var calls atomic.Int32
	var healthy atomic.Bool
	zero := float64(0)
	m.Measure = func(_ context.Context, c model.Candidate, _ config.Edgetunnel) (Info, error) {
		calls.Add(1)
		if c.IP.String() == "192.0.2.2" && !healthy.Load() {
			return Info{}, errors.New("proxy_request_failed")
		}
		return Info{IP: netip.MustParseAddr("203.0.113.8"), Score: &zero}, nil
	}
	started, err := m.Start(c, "official", "original", keys, "")
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, m)
	if done.State != "partial" || done.Items[0].State != "passed" || done.Items[1].State != "failed" || calls.Load() != 2 {
		t.Fatalf("task: %+v", done)
	}
	raw, err := s.Read("state/exit-risk.json", 1<<20)
	if err != nil || strings.Contains(string(raw), c.Edgetunnel.UUID) {
		t.Fatal("credentials persisted")
	}
	m.Close()
	m, err = Open(s, m.jobs, m.Maintenance)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Check = func(context.Context) error { return nil }
	m.interval = time.Millisecond
	m.Measure = func(_ context.Context, c model.Candidate, _ config.Edgetunnel) (Info, error) {
		calls.Add(1)
		if c.IP.String() == "192.0.2.1" {
			t.Error("resumed successful endpoint")
		}
		return Info{IP: netip.MustParseAddr("203.0.113.8"), Score: &zero}, nil
	}
	changed := c.Clone()
	changed.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000002"
	if _, err = m.Start(changed, "official", "original", nil, started.ID); err == nil {
		t.Fatal("credentials changed across resume")
	}
	if _, err = m.Start(c, "official", "other", nil, started.ID); err == nil {
		t.Fatal("snapshot changed across resume")
	}
	if _, err = m.Start(c, "official", "original", nil, started.ID); err != nil {
		t.Fatal(err)
	}
	done = awaitTask(t, m)
	if done.State != "succeeded" || calls.Load() != 3 || !done.Items[1].Cached || *done.Items[1].Info.Score != 0 {
		t.Fatalf("resume/cache: %+v", done)
	}
	if _, err = m.Start(c, "official", "original", nil, started.ID); err == nil {
		t.Fatal("successful task resumed")
	}
}

func TestRiskRateLimitCancellationAndWriteFailure(t *testing.T) {
	for _, mode := range []string{"rate_limit", "cancel", "write"} {
		t.Run(mode, func(t *testing.T) {
			m, s, c, keys := riskFixture(t)
			var calls atomic.Int32
			began := make(chan struct{}, 1)
			m.Measure = func(ctx context.Context, _ model.Candidate, _ config.Edgetunnel) (Info, error) {
				calls.Add(1)
				if mode == "rate_limit" {
					return Info{}, &RateLimit{RetryAfter: time.Now().Add(time.Hour)}
				}
				began <- struct{}{}
				<-ctx.Done()
				return Info{}, ctx.Err()
			}
			if mode == "write" {
				if err := s.Write("state/exit-risk.json/blocked", []byte("x")); err != nil {
					t.Fatal(err)
				}
			}
			_, err := m.Start(c, "official", "original", keys, "")
			if mode == "write" {
				if err == nil || calls.Load() != 0 {
					t.Fatal("measured without persistence")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "cancel" {
				<-began
				m.Cancel()
			}
			done := awaitTask(t, m)
			if calls.Load() != 1 || done.Items[1].State != "pending" {
				t.Fatalf("stage did not stop: %+v", done)
			}
			if mode == "rate_limit" {
				if _, err = m.Start(c, "official", "original", nil, done.ID); err == nil {
					t.Fatal("ignored Retry-After")
				}
			}
		})
	}
}
