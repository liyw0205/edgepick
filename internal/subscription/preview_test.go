package subscription

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestPreviewWithWSVerificationExcludesFailedHandshakes(t *testing.T) {
	cfg := config.Default()
	cfg.Revision = 5
	cfg.Optimization.VerifyWSBeforePublish = true
	cfg.Edgetunnel = config.Edgetunnel{Host: "edge.example.com", UUID: "00000000-0000-4000-8000-000000000001", WSPath: "/ws"}
	sub := Subscription{ID: "test", Revision: 2, ProfileIDs: []string{"official"}, Family: "dual", Scheme: "all", NodeLimit: 2, SortMetric: "tcpMeanMs"}
	snap := model.Snapshot{RunID: "run-ws", ProfileID: "official", ConfigRevision: 5, FinishedAt: time.Now(), SortMetric: "tcpMeanMs", Results: []model.Result{
		previewResult("192.0.2.1", "HKG", 10, nil),
		previewResult("192.0.2.2", "HKG", 20, nil),
		previewResult("192.0.2.3", "HKG", 30, nil),
	}}
	p, err := buildPreview(sub, cfg, []model.Snapshot{snap}, Publication{}, false, func(_ context.Context, candidate model.Candidate, _ config.Optimization, _ config.Edgetunnel) error {
		if candidate.IP.String() == "192.0.2.1" {
			return context.DeadlineExceeded
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Nodes) != 2 || p.WSVerificationPending != 0 || p.Nodes[0].Address != "192.0.2.2" || p.Nodes[1].Address != "192.0.2.3" {
		t.Fatalf("preview did not apply live WS filtering: %+v", p)
	}
}

func previewResult(ip, colo string, latency float64, download *model.DownloadMeasurement) model.Result {
	return model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(ip), Port: 443, Scheme: "https"}, TraceVerified: true, Colo: colo, TCPMeanMs: latency, Download: download}
}

func TestBuildPreviewComputesDiffAndDoesNotMutateCurrentPublication(t *testing.T) {
	cfg := config.Default()
	cfg.Revision = 7
	cfg.Edgetunnel = config.Edgetunnel{Host: "edge.example", UUID: "uuid", WSPath: "/ws"}
	sub := Subscription{ID: "test", Revision: 4, ProfileIDs: []string{"official"}, Family: "dual", Scheme: "all", NodeLimit: 10, SortMetric: "tcpMeanMs"}
	snap := model.Snapshot{RunID: "run-1", ProfileID: "official", ConfigRevision: 7, FinishedAt: time.Now(), Results: []model.Result{previewResult("192.0.2.1", "SJC", 20, &model.DownloadMeasurement{State: "passed", MiBps: 5}), previewResult("192.0.2.2", "LHR", 40, nil)}}
	current := Publication{ID: "old", Nodes: []Node{{Address: "192.0.2.1", Port: 443, TLS: true, Region: "North America", Latency: 30}, {Address: "192.0.2.9", Port: 443, TLS: true, Region: "Europe", Latency: 50}}, Diagnostics: &model.PublicationDiagnostics{CoveragePercent: 25}}
	got, err := BuildPreview(sub, cfg, []model.Snapshot{snap}, current, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 2 || len(got.Additions) != 1 || len(got.Removals) != 1 {
		t.Fatalf("unexpected preview diff: nodes=%d additions=%d removals=%d", len(got.Nodes), len(got.Additions), len(got.Removals))
	}
	if got.Additions[0].Address != "192.0.2.2" || got.Removals[0].Address != "192.0.2.9" {
		t.Fatalf("wrong diff: %+v %+v", got.Additions, got.Removals)
	}
	if got.MeanLatencyMs != 30 || got.DownloadCoverage != 50 || got.PreviousCoverage != 25 {
		t.Fatalf("wrong metrics: latency=%v coverage=%v previous=%v", got.MeanLatencyMs, got.DownloadCoverage, got.PreviousCoverage)
	}
	if current.ID != "old" || current.Nodes[1].Address != "192.0.2.9" {
		t.Fatal("preview changed current publication")
	}
	if !got.Current(7, 4, []model.Snapshot{snap}) {
		t.Fatal("matching preview inputs reported stale")
	}
	snap.RunID = "new"
	if got.Current(7, 4, []model.Snapshot{snap}) {
		t.Fatal("changed snapshot run accepted")
	}
	if got.Current(8, 4, []model.Snapshot{snap}) {
		t.Fatal("changed config revision accepted")
	}
	if got.Current(7, 5, []model.Snapshot{snap}) {
		t.Fatal("changed subscription revision accepted")
	}
}

func TestBuildPreviewRequiresExplicitConfirmationAboveDropThreshold(t *testing.T) {
	cfg := config.Default()
	cfg.Revision = 3
	sub := Subscription{ID: "test", Revision: 2, ProfileIDs: []string{"official"}, Family: "dual", Scheme: "all", NodeLimit: 10, SortMetric: "tcpMeanMs", MaxDropPercent: 25}
	snap := model.Snapshot{RunID: "run", ProfileID: "official", FinishedAt: time.Now(), Results: []model.Result{previewResult("192.0.2.1", "SJC", 20, nil)}}
	current := Publication{Nodes: []Node{{Address: "192.0.2.1", Port: 443, TLS: true}, {Address: "192.0.2.2", Port: 443, TLS: true}, {Address: "192.0.2.3", Port: 443, TLS: true}, {Address: "192.0.2.4", Port: 443, TLS: true}}}
	preview, err := BuildPreview(sub, cfg, []model.Snapshot{snap}, current, false)
	if err == nil || !preview.ConfirmationRequired || preview.DropPercent != 75 {
		t.Fatalf("expected confirmation-required 75%% drop; preview=%+v err=%v", preview, err)
	}
	confirmed, err := BuildPreview(sub, cfg, []model.Snapshot{snap}, current, true)
	if err != nil || !confirmed.ConfirmationRequired {
		t.Fatalf("explicit confirmation did not allow preview: %+v err=%v", confirmed, err)
	}
}
