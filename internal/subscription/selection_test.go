package subscription

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestRegionalQuotaAfterDownloadAndWSAllowsBackups(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	j, err := jobs.Open(s)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 1024)) }))
	defer fixture.Close()
	j.Families = func() (bool, bool) { return true, true }
	j.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		return model.Result{Candidate: c, TraceVerified: true, Colo: "SIN", TCPMeanMs: float64(c.IP.As4()[3])}, nil
	}
	j.Downloader.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
	}
	c := config.Default()
	c.Optimization.VerifyWSBeforePublish = true
	var lines []string
	for n := 1; n <= 20; n++ {
		lines = append(lines, fmt.Sprintf("192.0.2.%d:80", n))
	}
	c.Sources = []config.Source{{ID: "local", Kind: "text", Content: strings.Join(lines, "\n"), Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs, p.HTTPPorts, p.HTTPSPorts = []string{"local"}, []int{80}, nil
	c.Profiles["relay"] = p
	c.Optimization.PerRegionLimit = 10
	c.Optimization.Download = config.DownloadOptions{Enabled: true, URL: fixture.URL, MaxCandidates: 5}
	started, err := j.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		started, _ = j.Get(started.ID)
		if started.State != "running" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if started.State != "succeeded" {
		t.Fatalf("job: %+v", started)
	}
	snapshot, err := j.Results("relay", "")
	if err != nil || len(snapshot.Results) != 10 || snapshot.Download.Passed != 5 || snapshot.Download.NotTested != 15 {
		t.Fatalf("snapshot: %+v %v", snapshot, err)
	}
	m, err := Open(s, j.PublicationResults)
	if err != nil {
		t.Fatal(err)
	}
	m.Verify = func(_ context.Context, c model.Candidate, _ config.Optimization, _ config.Edgetunnel) error {
		if c.IP.As4()[3] <= 7 {
			return errors.New("fixture WS 403")
		}
		return nil
	}
	c.Edgetunnel.Host = "worker.example.com"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
	// Later settings cannot change the original snapshot's region quota.
	c.Optimization.PerRegionLimit = 1
	pub, err := m.Generate(context.Background(), c, "relay")
	if err != nil || pub.NodeCount != 10 || pub.GenerationReport.WSAttempted != 20 || pub.GenerationReport.WSPassed != 13 {
		t.Fatalf("valid backups lost before WS: %+v %v", pub, err)
	}
	var saved Publication
	if err := s.ReadJSON("subscriptions/relay/"+pub.CurrentRevision+".json", &saved); err != nil {
		t.Fatal(err)
	}
	for _, node := range saved.Nodes {
		if netip.MustParseAddr(node.Address).As4()[3] <= 7 {
			t.Fatal("failed WS published")
		}
	}
	unchanged, _ := j.Results("relay", "")
	if len(unchanged.Results) != 10 || unchanged.RunID != snapshot.RunID {
		t.Fatal("publication changed optimization snapshot")
	}
}

func TestDistinctSchemesCanShareAnIP(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var results []model.Result
	for n := 1; n <= 10; n++ {
		for _, scheme := range []string{"http", "https"} {
			results = append(results, model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", n)), Port: 443, Scheme: scheme}, TraceVerified: true, Colo: "SIN", TCPMeanMs: float64(n)})
		}
	}
	m, err := Open(s, func(string, string) (model.Snapshot, error) {
		return model.Snapshot{RunID: "original", Results: results, SortMetric: "tcpMeanMs", Parameters: &model.RunParameters{Optimization: config.Optimization{TopN: 100, PerRegionLimit: 5}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Edgetunnel.Host = "worker.example.com"
	c.Edgetunnel.UUID = "00000000-0000-4000-8000-000000000001"
	m.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error { return nil }
	pub, err := m.Generate(context.Background(), c, "official")
	if err != nil || pub.NodeCount != 5 {
		t.Fatalf("unexpected regional quota: %d %v", pub.NodeCount, err)
	}
	var saved Publication
	if err := s.ReadJSON("subscriptions/official/"+pub.CurrentRevision+".json", &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Nodes) != 5 || saved.Nodes[0].Address != saved.Nodes[1].Address || saved.Nodes[0].TLS == saved.Nodes[1].TLS {
		t.Fatal("distinct schemes on the fastest IP were not retained")
	}
}
