package jobs

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestDownloadJobPersistsEvidenceAndKeepsPreviousOnFailure(t *testing.T) {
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
	var unavailable atomic.Bool
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unavailable.Load() || r.Header.Get("Range") != "" {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write(make([]byte, 2048))
	}))
	defer fixture.Close()
	m.Downloader.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
	}
	m.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		return model.Result{Candidate: c, TraceVerified: true, Colo: "HKG", TCPMeanMs: 20}, nil
	}
	row := model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 80, Scheme: "http"}}
	if err = s.WriteJSON("results/relay/original/snapshot.json", model.Snapshot{RunID: "original", Results: []model.Result{row}}); err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	p := c.Profiles["relay"]
	p.HTTPPorts = []int{80}
	c.Profiles["relay"] = p
	c.Optimization.Download = config.DownloadOptions{Enabled: true, URL: fixture.URL + "/file?credential=never-store-this"}
	run := func() Job {
		t.Helper()
		j, err := m.StartRetest(c, "relay", "original", []string{row.Key()}, false)
		if err != nil {
			t.Fatal(err)
		}
		return awaitRetest(t, m, j.ID)
	}
	j := run()
	if j.State != "succeeded" || j.Download == nil || j.Download.Passed != 1 {
		t.Fatalf("download not connected to job: %+v", j)
	}
	snapshot, err := m.Results("relay", "")
	if err != nil || snapshot.Download == nil || snapshot.Results[0].Download == nil || snapshot.Download.Bytes != 2048 || snapshot.Download.Preflight.State != "failed" || snapshot.Download.Preflight.HTTPStatus != 503 {
		t.Fatalf("download snapshot: %+v %v", snapshot, err)
	}
	encoded, _ := json.Marshal(snapshot)
	if strings.Contains(string(encoded), "never-store-this") {
		t.Fatal("snapshot contains URL credential")
	}
	j.Download.Items[0].Bytes = 999
	copy, _ := m.Get(j.ID)
	if copy.Download.Items[0].Bytes == 999 {
		t.Fatal("job download report alias")
	}
	unavailable.Store(true)
	failed := run()
	if failed.State != "failed" || failed.Download.StopReason != "no_endpoint_passed" || !strings.Contains(failed.Error, "download validation (no_endpoint_passed)") || failed.Download.Failed != 1 || len(failed.Download.Items) != 1 {
		t.Fatalf("failed preflight: %+v", failed)
	}
	current, _ := m.Results("relay", "")
	if current.RunID != snapshot.RunID {
		t.Fatal("download failure replaced current snapshot")
	}
}
