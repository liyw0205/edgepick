package jobs

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestDownloadSelectionDoesNotCollapseToFastestRegion(t *testing.T) {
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
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 1024))
	}))
	defer fixture.Close()
	m.Families = func() (bool, bool) { return true, true }
	m.Downloader.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
	}
	m.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
		n := int(candidate.IP.As4()[3])
		colo := "SIN"
		if n > 20 {
			colo = "FRA"
		}
		if n > 40 {
			colo = "LAX"
		}
		return model.Result{Candidate: candidate, TraceVerified: true, Colo: colo, TCPMeanMs: float64(n) + float64(candidate.Port)/10000}, nil
	}
	c := config.Default()
	var lines []string
	for n := 1; n <= 60; n++ {
		for _, port := range []int{80, 8080} {
			lines = append(lines, fmt.Sprintf("192.0.2.%d:%d", n, port))
		}
	}
	c.Sources = []config.Source{{ID: "local", Name: "Local", Kind: "text", Content: strings.Join(lines, "\n"), Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs, p.HTTPPorts, p.HTTPSPorts = []string{"local"}, []int{80, 8080}, nil
	c.Profiles["relay"] = p
	c.Optimization.Download = config.DownloadOptions{Enabled: true, URL: fixture.URL, MaxCandidates: 20}
	j, err := m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, _ = m.Get(j.ID)
		if j.State != "running" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	snapshot, err := m.Results("relay", "")
	if err != nil || j.State != "succeeded" {
		t.Fatalf("download job did not succeed: %+v %v", j, err)
	}
	regions, ips := map[string]int{}, map[string]bool{}
	for i, result := range snapshot.Results {
		regions[result.Colo]++
		if ips[result.IP.String()] || (result.Download != nil) != (i < 20) || result.Download != nil && result.Download.State != "passed" {
			t.Fatalf("duplicate or misranked endpoint at %d", i)
		}
		ips[result.IP.String()] = true
	}
	if len(snapshot.Results) != 30 || len(regions) != 3 || snapshot.Download.Passed != 20 || snapshot.Download.Selected != 20 {
		t.Fatalf("shortlist wasted by ports/region: retained=%d regions=%v download=%+v", len(snapshot.Results), regions, snapshot.Download)
	}
	pool, err := m.PublicationResults("relay", j.ID)
	if err != nil || len(pool.Results) != 120 {
		t.Fatalf("publication pool truncated: %d, %v", len(pool.Results), err)
	}
	for region, count := range regions {
		if count > c.Optimization.PerRegionLimit {
			t.Fatalf("region %s exceeded quota: %d", region, count)
		}
	}
}
