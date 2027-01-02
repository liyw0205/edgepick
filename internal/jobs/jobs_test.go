package jobs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/optimizer"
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
	c.Optimization.Download.Enabled = false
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
	finished := wait(j.ID)
	if finished.State != "succeeded" || finished.ResultCount != 2 {
		t.Fatalf("task failed: %+v", finished)
	}
	if len(finished.SourceReports) != 1 || finished.SourceReports[0].Status != "local_content" || finished.SourceReports[0].CandidateCount != 3 {
		t.Fatalf("job source report missing: %+v", finished.SourceReports)
	}
	snapshot, err := m.Results("relay", "")
	if err != nil || snapshot.RunID != j.ID || len(snapshot.Results) != 2 {
		t.Fatal("snapshot missing")
	}
	if snapshot.SortMetric != c.Optimization.SortMetric || snapshot.Parameters == nil || snapshot.Parameters.Optimization != c.Optimization || snapshot.Parameters.Profile.Family != p.Family {
		t.Fatalf("snapshot parameters missing: %+v", snapshot.Parameters)
	}
	if len(snapshot.SourceReports) != 1 || snapshot.SourceReports[0].SourceID != "local" {
		t.Fatalf("snapshot source reports missing: %+v", snapshot.SourceReports)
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

func TestCandidateHistoryIsProfileScopedAndReprobed(t *testing.T) {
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
	c.Optimization.Download.Enabled = false
	c.Optimization.NetworkID = "home"
	c.Sources = []config.Source{{ID: "local", Name: "Local", Kind: "text", Content: "192.0.2.1:443", Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs = []string{"local"}
	c.Profiles["relay"] = p
	var firstProbe, secondProbe atomic.Int32
	m.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
		if candidate.IP.String() == "192.0.2.1" {
			firstProbe.Add(1)
		}
		return model.Result{Candidate: candidate, TCPMeanMs: float64(candidate.Port), TraceVerified: true, Colo: "HKG"}, nil
	}
	wait := func(id string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			job, _ := m.Get(id)
			if job.State != "running" {
				if job.State != "succeeded" {
					t.Fatalf("job failed: %+v", job)
				}
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("job timed out")
	}
	j, err := m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	wait(j.ID)
	c.Sources[0].Content = "192.0.2.2:443"
	m.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
		if candidate.IP.String() == "192.0.2.1" {
			secondProbe.Add(1)
		}
		return model.Result{Candidate: candidate, TCPMeanMs: float64(candidate.Port), TraceVerified: true, Colo: "HKG"}, nil
	}
	j, err = m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	wait(j.ID)
	if secondProbe.Load() != 1 {
		t.Fatalf("historical candidate not re-probed exactly once: %d", secondProbe.Load())
	}
	if candidateHistoryNamespace("home", "relay") == candidateHistoryNamespace("work", "relay") || candidateHistoryNamespace("home", "relay") == candidateHistoryNamespace("home", "official") {
		t.Fatal("history namespaces are not isolated")
	}
	if firstProbe.Load() != 1 {
		t.Fatalf("unexpected initial probe count: %d", firstProbe.Load())
	}
}

func TestEmptyNetworkSelectionDisablesCandidateHistory(t *testing.T) {
	if c := config.Default(); c.Optimization.NetworkID != "" {
		t.Fatalf("legacy default must disable history, got %q", c.Optimization.NetworkID)
	}
	if candidateHistoryEnabled("") || !candidateHistoryEnabled("home") {
		t.Fatal("history enablement must require explicit selection")
	}
	p := optimizer.NewHistoryPool(10, time.Hour)
	candidate := model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}
	p.Add(candidateHistoryNamespace("", "relay"), []model.Candidate{candidate}, time.Now())
	if got := p.Candidates(candidateHistoryNamespace("home", "relay"), time.Now()); len(got) != 0 {
		t.Fatal("history leaked across network namespace")
	}
}

func TestPublicationRequiresConfiguredCredentials(t *testing.T) {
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
	if _, err = m.Start(config.Default(), "official", true); err == nil || !strings.Contains(err.Error(), "HOST and UUID") {
		t.Fatalf("missing credentials were not rejected: %v", err)
	}
}

func TestBuiltInTraceProbeDoesNotDependOnTunnel(t *testing.T) {
	for _, configured := range []bool{false, true} {
		t.Run(fmt.Sprintf("credentials=%v", configured), func(t *testing.T) {
			var traceRequests, tunnelRequests atomic.Int32
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/cdn-cgi/trace" {
					tunnelRequests.Add(1)
					http.Error(w, "tunnel unavailable", http.StatusBadGateway)
					return
				}
				traceRequests.Add(1)
				if r.Host != "speed.cloudflare.com" {
					t.Errorf("unexpected trace host: %s", r.Host)
				}
				fmt.Fprint(w, "ip=192.0.2.9\ncolo=HKG\n")
			}))
			defer fixture.Close()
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
			c.Optimization.Download.Enabled = false
			c.Optimization.ActiveProfile = "relay"
			c.Optimization.Samples = 1
			c.Sources = []config.Source{{ID: "fixture", Kind: "text", Content: strings.TrimPrefix(fixture.URL, "http://"), Enabled: true}}
			c.Profiles["relay"] = config.Profile{Family: "ipv4", HTTPPorts: []int{fixture.Listener.Addr().(*net.TCPAddr).Port}, SourceIDs: []string{"fixture"}, RespectDeclaredPorts: true}
			if configured {
				c.Edgetunnel = config.Edgetunnel{Host: "worker.example.net", UUID: "12345678-1234-4234-8234-123456789abc", WSPath: "/ws"}
			}
			job, err := m.Start(c, "relay")
			if err != nil {
				t.Fatalf("trace-only optimization rejected: %v", err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for m.Active() != "" && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			finished, _ := m.Get(job.ID)
			if finished.State != "succeeded" || finished.ResultCount != 1 {
				t.Fatalf("working trace discarded due to unavailable tunnel: %+v", finished)
			}
			if traceRequests.Load() != 1 || tunnelRequests.Load() != 0 {
				t.Fatalf("trace=%d tunnel=%d", traceRequests.Load(), tunnelRequests.Load())
			}
			snapshot, err := m.Results("relay", "")
			if err != nil || len(snapshot.Results) != 1 || !snapshot.Results[0].TraceVerified || snapshot.Results[0].ProxyMeanMs != 0 || snapshot.Results[0].TCPMeanMs <= 0 {
				t.Fatalf("invalid trace snapshot: %+v err=%v", snapshot, err)
			}
		})
	}
}

func TestRegionQuotaAppliedToPublishedSnapshotsAndExport(t *testing.T) {
	for _, profile := range []string{"official", "relay"} {
		for _, quota := range []int{0, 5, 10} {
			t.Run(fmt.Sprintf("%s/%d", profile, quota), func(t *testing.T) {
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
				c.Optimization.Download.Enabled = false
				c.Optimization.ActiveProfile = profile
				c.Optimization.TopN = 50
				c.Optimization.PerRegionLimit = quota
				var content strings.Builder
				for i := 1; i <= 60; i++ {
					fmt.Fprintf(&content, "192.0.2.%d/32\n", i)
				}
				if profile == "relay" {
					c.Sources = []config.Source{{ID: "fixture", Kind: "text", Content: content.String(), Enabled: true}}
				} else {
					fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, content.String()) }))
					defer fixture.Close()
					c.Sources = []config.Source{{ID: "official-v4", Kind: "official", URL: fixture.URL, Enabled: true}}
					m.Fetcher.Client = fixture.Client()
				}
				p := c.Profiles[profile]
				p.SourceIDs = []string{c.Sources[0].ID}
				c.Profiles[profile] = p
				m.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
					i := int(candidate.IP.As4()[3])
					colo := "HKG"
					if i > 40 {
						colo = "NRT"
					}
					return model.Result{Candidate: candidate, Colo: colo, TCPMeanMs: float64(i), TraceVerified: true}, nil
				}
				job, err := m.Start(c, profile)
				if err != nil {
					t.Fatal(err)
				}
				deadline := time.Now().Add(5 * time.Second)
				for m.Active() != "" && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				finished, _ := m.Get(job.ID)
				if finished.State != "succeeded" {
					t.Fatalf("%+v", finished)
				}
				snapshot, err := m.Results(profile, "")
				if err != nil {
					t.Fatal(err)
				}
				want := 50
				if quota > 0 {
					want = quota * 2
				}
				if len(snapshot.Results) != want || finished.ResultCount != want {
					t.Fatalf("got %d results, want %d", len(snapshot.Results), want)
				}
				counts := map[string]int{}
				for _, r := range snapshot.Results {
					counts[r.Region]++
					if r.Source != profile {
						t.Fatal("wrong source in snapshot")
					}
				}
				if quota > 0 && (counts["中国香港"] != quota || counts["日本东京"] != quota) {
					t.Fatalf("region counts: %v", counts)
				}
				exported, err := os.ReadFile(s.Path("ip_test.txt"))
				if err != nil {
					t.Fatal(err)
				}
				if string(exported) != string(Export(snapshot.Results)) {
					t.Fatal("export did not use region-filtered snapshot")
				}
			})
		}
	}
}

func TestDualStackWithOneRoute(t *testing.T) {
	for _, v4 := range []bool{false, true} {
		t.Run(map[bool]string{true: "ipv4-only", false: "ipv6-only"}[v4], func(t *testing.T) {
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
			m.Families = func() (bool, bool) { return v4, !v4 }
			c := config.Default()
			c.Optimization.Download.Enabled = false
			c.Sources = []config.Source{{ID: "fixture", Name: "Fixture", Kind: "text", Content: "192.0.2.1:443\n[2001:db8::1]:443", Enabled: true}}
			p := c.Profiles["relay"]
			p.Family = "dual"
			p.SourceIDs = []string{"fixture"}
			c.Profiles["relay"] = p
			m.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
				if candidate.IP.Is4() != v4 {
					return model.Result{}, errors.New("wrong family reached dialer")
				}
				return model.Result{Candidate: candidate, TCPMeanMs: 10, TraceVerified: true}, nil
			}
			j, err := m.Start(c, "relay")
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				finished, _ := m.Get(j.ID)
				if finished.State != "running" {
					if finished.State != "succeeded" || finished.ResultCount != 1 {
						t.Fatalf("%+v", finished)
					}
					return
				}
				time.Sleep(time.Millisecond)
			}
			t.Fatal("job timed out")
		})
	}
}
