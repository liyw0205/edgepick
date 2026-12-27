package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/source"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestSourceFailuresPreserveSnapshotAndDiagnostics(t *testing.T) {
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
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if unavailable.Load() {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte("192.0.2.1:443\n192.0.2.1:8443\n"))
	}))
	defer fixture.Close()
	m.Fetcher.Client = fixture.Client()
	m.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		return model.Result{Candidate: c, TraceVerified: true, Colo: "HKG", Diagnostics: &model.SampleDiagnostics{Attempts: 3, Failures: map[string]int{"http_status": 1}}}, nil
	}
	c := config.Default()
	c.Optimization.Download.Enabled = false
	c.Optimization.SourceCacheMaxAgeHours = 1
	c.Sources = []config.Source{{ID: "fixture", Kind: "text", URL: fixture.URL, Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs = []string{"fixture"}
	c.Profiles["relay"] = p
	run := func() Job {
		t.Helper()
		j, err := m.Start(c, "relay")
		if err != nil {
			t.Fatal(err)
		}
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
			j, _ = m.Get(j.ID)
			if j.State != "running" {
				return j
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("job did not complete")
		return Job{}
	}
	first := run()
	if first.State != "succeeded" || first.Counts.SourcesSucceeded != 1 || first.Counts.Candidates != 2 || first.Counts.ProbePassed != 2 || first.Counts.Filtered != 1 || first.Counts.Retained != 1 || first.Progress.Diagnostics.Failures["http_status"] != 2 {
		t.Fatalf("incorrect first job: %+v", first)
	}
	first.Counts.ProbePassed = 999
	first.Progress.Diagnostics.Failures["http_status"] = 999
	*first.SourceReports[0].FetchedAt = time.Time{}
	copy, _ := m.Get(first.ID)
	if copy.Counts.ProbePassed != 2 || copy.Progress.Diagnostics.Failures["http_status"] != 2 || copy.SourceReports[0].FetchedAt.IsZero() {
		t.Fatal("job read modified internal state")
	}
	snapshot, err := m.Results("relay", "")
	if err != nil || snapshot.Diagnostics.Attempts != 6 || snapshot.Counts.Filtered != 1 || len(snapshot.SourceReports) != 1 {
		t.Fatalf("snapshot missing evidence: %+v %v", snapshot, err)
	}
	unavailable.Store(true)
	sum := sha256.Sum256([]byte("fixture\x00" + fixture.URL))
	path := "sources/" + hex.EncodeToString(sum[:]) + ".json"
	var cache source.Cache
	if err = s.ReadJSON(path, &cache); err != nil {
		t.Fatal(err)
	}
	cache.FetchedAt = time.Now().Add(-2 * time.Hour)
	if err = s.WriteJSON(path, cache); err != nil {
		t.Fatal(err)
	}
	failed := run()
	if failed.State != "failed" || failed.Counts.SourcesFailed != 1 || failed.Counts.Candidates != 0 || failed.SourceReports[0].FailureCategory != "cache_expired" {
		t.Fatalf("job did not enforce cache age: %+v", failed)
	}
	c.Sources[0].URL, c.Sources[0].Content = "", "fe80::1%eth0"
	failed = run()
	if failed.State != "failed" || failed.SourceReports[0].Status != "invalid_response" || failed.SourceReports[0].InvalidEntryCount != 1 {
		t.Fatalf("zoned input did not fail cleanly: %+v", failed)
	}
	if strings.Join(failed.Warnings, " ") == "" || !strings.Contains(failed.Error, "来源内容无法解析") {
		t.Fatalf("source failure detail was not retained: %+v", failed)
	}
	current, err := m.Results("relay", "")
	if err != nil || current.RunID != first.ID {
		t.Fatal("source failure replaced previous snapshot")
	}
}
