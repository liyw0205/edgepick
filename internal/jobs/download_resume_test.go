package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestDownloadResumeAfterRestartSkipsCachedSourceAndProbe(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.Close() }()
	var unavailable atomic.Bool
	var sourceCalls, probeCalls atomic.Int32
	sourceFixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceCalls.Add(1)
		if unavailable.Load() {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte("192.0.2.1\n192.0.2.2\n"))
	}))
	defer sourceFixture.Close()
	downloadFixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			_, _ = w.Write(make([]byte, 1024))
			return
		}
		if unavailable.Load() {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write(make([]byte, 4096))
	}))
	defer downloadFixture.Close()
	m.Families = func() (bool, bool) { return true, true }
	m.Probe = func(_ context.Context, candidate model.Candidate, _ config.Optimization) (model.Result, error) {
		probeCalls.Add(1)
		return model.Result{Candidate: candidate, TraceVerified: true, Colo: "HKG", TCPMeanMs: float64(candidate.IP.As4()[3])}, nil
	}
	c := config.Default()
	c.Optimization.Download.Enabled = false
	c.Sources = []config.Source{{ID: "fixture", Name: "Cloudflare IPv4", Kind: "text", URL: sourceFixture.URL, Enabled: true}}
	p := c.Profiles["relay"]
	p.SourceIDs, p.HTTPPorts, p.HTTPSPorts = []string{"fixture"}, []int{80}, nil
	c.Profiles["relay"] = p
	c.Optimization.TopN = 2
	start, err := m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	if done := awaitRetest(t, m, start.ID); done.State != "succeeded" {
		t.Fatalf("initial: %+v", done)
	}
	original, _ := m.Results("relay", "")
	unavailable.Store(true)
	c.Optimization.Download = config.DownloadOptions{Enabled: true, URL: downloadFixture.URL + "/file?token=do-not-store"}
	m.Downloader.DialContext = func(ctx context.Context, _, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", downloadFixture.Listener.Addr().String())
	}
	start, err = m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	failed := awaitRetest(t, m, start.ID)
	if failed.State != "failed" || failed.DownloadResumeUntil == nil || failed.Download.Failed != 2 || !strings.Contains(strings.Join(failed.Warnings, " "), "已使用此前验证过的缓存") {
		t.Fatalf("cache warning blocked pipeline or checkpoint missing: %+v", failed)
	}
	previous, _ := m.Results("relay", "")
	if previous.RunID != original.RunID {
		t.Fatal("failed download replaced previous results")
	}
	raw, err := s.Read(downloadCheckpointPath(failed.ID), 1<<20)
	if err != nil || strings.Contains(string(raw), "do-not-store") {
		t.Fatalf("checkpoint secret or unavailable: %v", err)
	}
	beforeSources, beforeProbes := sourceCalls.Load(), probeCalls.Load()
	m.Close()
	// Reproduce a process exit with a persisted running download stage.
	var persisted []Job
	if err := s.ReadJSON("state/jobs.json", &persisted); err != nil {
		t.Fatal(err)
	}
	persisted[len(persisted)-1].State = "running"
	persisted[len(persisted)-1].Stage = "probe"
	if err := s.WriteJSON("state/jobs.json", persisted); err != nil {
		t.Fatal(err)
	}
	m, err = Open(s)
	if err != nil {
		t.Fatal(err)
	}
	interrupted, _ := m.Get(failed.ID)
	if interrupted.State != "interrupted" || interrupted.Stage != "download" || interrupted.DownloadResumeUntil == nil {
		t.Fatalf("lost restart checkpoint: %+v", interrupted)
	}
	m.Probe = func(context.Context, model.Candidate, config.Optimization) (model.Result, error) {
		t.Error("resume re-probed endpoints")
		return model.Result{}, errors.New("unexpected probe")
	}
	m.Downloader.DialContext = func(ctx context.Context, _, address string) (net.Conn, error) {
		if address != downloadFixture.Listener.Addr().String() && address != "192.0.2.1:80" && address != "192.0.2.2:80" {
			t.Errorf("endpoint changed: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", downloadFixture.Listener.Addr().String())
	}
	unavailable.Store(false)
	// Saved settings may change, but only download settings apply to this retry.
	c.Revision++
	c.Sources = nil
	c.Optimization.TopN = 1
	c.Optimization.VerifyWSBeforePublish = false
	p.HTTPPorts, p.HTTPSPorts = nil, []int{443}
	c.Profiles["relay"] = p
	resumed, err := m.StartDownloadResume(c, "relay", failed.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitRetest(t, m, resumed.ID)
	if done.State != "succeeded" || done.ResumedFromJobID != failed.ID || done.DownloadResumeUntil != nil || done.Download.Bytes != 9216 || sourceCalls.Load() != beforeSources || probeCalls.Load() != beforeProbes {
		t.Fatalf("resume: %+v", done)
	}
	current, err := m.Results("relay", "")
	if err != nil || current.RunID != done.ID || len(current.Results) != 2 || current.Parameters.Optimization.TopN != 2 || current.Parameters.Optimization.VerifyWSBeforePublish || current.ResumedFromJobID != failed.ID || current.ProbeFinishedAt.IsZero() {
		t.Fatalf("resumed snapshot: %+v %v", current, err)
	}
	if _, err := s.Read(downloadCheckpointPath(done.ID), 1<<20); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("successful checkpoint retained")
	}
	if _, err := m.StartDownloadResume(c, "relay", done.ID, false); err == nil {
		t.Fatal("resumed an already published task")
	}
}

func TestDownloadResumeCancellationBudgetAndGuards(t *testing.T) {
	for _, reason := range []string{"cancelled", "time_budget", "no_endpoint_passed"} {
		t.Run(reason, func(t *testing.T) {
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
			m.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
				return model.Result{Candidate: c, TraceVerified: true, Colo: "HKG", TCPMeanMs: 10}, nil
			}
			var healthy atomic.Bool
			started := make(chan struct{}, 1)
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "" || healthy.Load() {
					_, _ = w.Write(make([]byte, 2048))
					return
				}
				select {
				case started <- struct{}{}:
				default:
				}
				if reason == "no_endpoint_passed" {
					w.WriteHeader(503)
					return
				}
				<-r.Context().Done()
			}))
			defer fixture.Close()
			c := config.Default()
			p := c.Profiles["relay"]
			p.SourceIDs = []string{"fixture"}
			p.HTTPPorts = []int{80}
			p.HTTPSPorts = nil
			c.Profiles["relay"] = p
			c.Sources = []config.Source{{ID: "fixture", Kind: "text", Content: "192.0.2.1", Enabled: true}}
			c.Optimization.Download = config.DownloadOptions{Enabled: true, URL: fixture.URL, TotalTimeoutSeconds: 1, TimeoutMs: 3000}
			m.Downloader.DialContext = func(ctx context.Context, _, address string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
			}
			j, err := m.Start(c, "relay")
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("download did not start")
			}
			if _, err := m.StartDownloadResume(c, "relay", j.ID, false); !errors.Is(err, ErrBusy) {
				t.Fatalf("resume not serialized: %v", err)
			}
			if reason == "cancelled" {
				if err := m.Cancel(j.ID); err != nil {
					t.Fatal(err)
				}
			}
			failed := awaitRetest(t, m, j.ID)
			if reason == "time_budget" {
				if failed.State != "succeeded" || !failed.ResultsSaved || failed.DownloadResumeUntil != nil || failed.Download.StopReason != reason || failed.Download.NotTested != 1 {
					t.Fatal("stage deadline should publish the untested backup and clear the checkpoint")
				}
				return
			}
			if failed.DownloadResumeUntil == nil || failed.Download.StopReason != reason {
				t.Fatalf("checkpoint after %s: %+v", reason, failed)
			}
			disabled := c.Clone()
			disabled.Optimization.Download.Enabled = false
			if _, err := m.StartDownloadResume(disabled, "relay", j.ID, false); err == nil {
				t.Fatal("disabled retry could publish unmeasured endpoints")
			}
			if _, err := m.StartDownloadResume(c, "official", j.ID, false); err == nil {
				t.Fatal("cross-profile resume allowed")
			}
			var cp downloadCheckpoint
			if err := s.ReadJSON(downloadCheckpointPath(j.ID), &cp); err != nil {
				t.Fatal(err)
			}
			encoded, _ := json.Marshal(cp)
			cp.ProbedAt = time.Now().Add(-25 * time.Hour)
			if err := s.WriteJSON(downloadCheckpointPath(j.ID), cp); err != nil {
				t.Fatal(err)
			}
			if _, err := m.StartDownloadResume(c, "relay", j.ID, false); err == nil {
				t.Fatal("expired checkpoint accepted")
			}
			if err := json.Unmarshal(encoded, &cp); err != nil {
				t.Fatal(err)
			}
			cp.Snapshot.Results[0].TraceVerified = false
			if err := s.WriteJSON(downloadCheckpointPath(j.ID), cp); err != nil {
				t.Fatal(err)
			}
			if _, err := m.StartDownloadResume(c, "relay", j.ID, false); err == nil {
				t.Fatal("unverified checkpoint accepted")
			}
			if err := s.Write(downloadCheckpointPath(j.ID), encoded); err != nil {
				t.Fatal(err)
			}
			healthy.Store(true)
			resumed, err := m.StartDownloadResume(c, "relay", j.ID, false)
			if err != nil {
				t.Fatal(err)
			}
			if done := awaitRetest(t, m, resumed.ID); done.State != "succeeded" || done.Download.Passed != 1 {
				t.Fatalf("retry failed: %+v", done)
			}
		})
	}
}

func TestDownloadCheckpointWriteFailureDoesNotDownloadOrPublish(t *testing.T) {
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
	m.Probe = func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		return model.Result{Candidate: c, TraceVerified: true, TCPMeanMs: 1}, nil
	}
	m.Downloader.DialContext = func(context.Context, string, string) (net.Conn, error) {
		t.Error("download ran without durable checkpoint")
		return nil, errors.New("unexpected")
	}
	if err := s.Write("state/download-checkpoints", []byte("not a directory")); err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	p := c.Profiles["relay"]
	p.SourceIDs = []string{"fixture"}
	c.Profiles["relay"] = p
	c.Sources = []config.Source{{ID: "fixture", Kind: "text", Content: "192.0.2.1", Enabled: true}}
	c.Optimization.Download.Enabled = true
	j, err := m.Start(c, "relay")
	if err != nil {
		t.Fatal(err)
	}
	done := awaitRetest(t, m, j.ID)
	if done.State != "failed" || !strings.Contains(done.Error, "cannot save download checkpoint") || done.ResultsSaved || done.DownloadResumeUntil != nil {
		t.Fatalf("checkpoint write failure: %+v", done)
	}
	if downloadCheckpointPath("../../config") == "state/config.json" || downloadCheckpointPath("../../config") != "" {
		t.Fatal("unsafe checkpoint path")
	}
}
