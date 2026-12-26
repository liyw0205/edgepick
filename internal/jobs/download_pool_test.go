package jobs

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestDownloadCheckpointRetainsRegionsWithoutEarlyQuota(t *testing.T) {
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
	var healthy atomic.Bool
	var probes atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !healthy.Load() && r.Header.Get("Range") == "" {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write(make([]byte, 1024))
	}))
	defer fixture.Close()
	m.Families = func() (bool, bool) { return true, true }
	m.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		probes.Add(1)
		n := int(c.IP.As4()[3])
		colo := "SIN"
		if n > 210 {
			colo = "FRA"
		}
		return model.Result{Candidate: c, TraceVerified: true, Colo: colo, TCPMeanMs: float64(n)}, nil
	}
	m.Downloader.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
	}
	c := config.Default()
	var lines []string
	for n := 1; n <= 240; n++ {
		lines = append(lines, fmt.Sprintf("192.0.2.%d:80", n))
	}
	c.Sources = []config.Source{{ID: "local", Kind: "text", Content: strings.Join(lines, "\n"), Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs, p.HTTPPorts, p.HTTPSPorts = []string{"local"}, []int{80}, nil
	c.Profiles["relay"] = p
	c.Optimization.PerRegionLimit = 1
	c.Optimization.Download = config.DownloadOptions{Enabled: true, URL: fixture.URL, MaxCandidates: 240, Workers: 8}
	j, err := m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	failed := awaitRetest(t, m, j.ID)
	if failed.State != "failed" {
		t.Fatalf("expected failed download: %+v", failed)
	}
	var cp downloadCheckpoint
	if err := s.ReadJSON(downloadCheckpointPath(j.ID), &cp); err != nil {
		t.Fatal(err)
	}
	regions := map[string]int{}
	for _, r := range cp.Snapshot.Results {
		regions[r.Colo]++
	}
	if len(cp.Snapshot.Results) != 240 || regions["FRA"] != 30 || regions["SIN"] != 210 {
		t.Fatalf("early quota lost recovery candidates: %v", regions)
	}
	healthy.Store(true)
	c.Optimization.Download.MaxCandidates = 30
	resumed, err := m.StartDownloadResume(c, "relay", j.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitRetest(t, m, resumed.ID)
	snapshot, err := m.Results("relay", "")
	if err != nil || done.State != "succeeded" || done.Download.Passed != 30 || len(snapshot.Results) != 2 || probes.Load() != 240 {
		t.Fatalf("recovery selection: %+v %v probes=%d", done, err, probes.Load())
	}
}
