package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestPublicationGatesAfterFilteringAndDuringVerification(t *testing.T) {
	for _, mode := range []string{"family", "duplicate", "mixed-stale", "zero-time", "expires-during-ws", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			results := []model.Result{
				{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https", SourceIDs: []string{"fixture"}}, TraceVerified: true},
				{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::1"), Port: 8443, Scheme: "https", SourceIDs: []string{"fixture"}}, TraceVerified: true},
			}
			failing := false
			m, err := Open(s, func(profile, _ string) (model.Snapshot, error) {
				finished := time.Now()
				if failing {
					switch mode {
					case "mixed-stale":
						if profile == "relay" {
							finished = finished.Add(-2 * time.Hour)
						}
					case "zero-time":
						finished = time.Time{}
					case "expires-during-ws":
						finished = finished.Add(-time.Hour + 500*time.Millisecond)
					}
				}
				return model.Snapshot{RunID: "fixture", FinishedAt: finished, SortMetric: "tcpMeanMs", Results: results}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			c := config.Default()
			c.Optimization.VerifyWSBeforePublish = true
			c.Edgetunnel.Host, c.Edgetunnel.UUID = "fixture.example.test", "00000000-0000-4000-8000-000000000001"
			m.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error { return nil }
			published, err := m.Generate(context.Background(), c, "official")
			if err != nil {
				t.Fatal(err)
			}
			before, err := s.Read("subscriptions/official/"+published.CurrentRevision+".json", 8<<20)
			if err != nil {
				t.Fatal(err)
			}
			info, err := m.PublicationInfo("official")
			storedReport, _ := json.Marshal(info.Diagnostics)
			immediateReport, _ := json.Marshal(published.GenerationReport)
			if err != nil || info.Diagnostics == nil || string(storedReport) != string(immediateReport) {
				t.Fatalf("diagnostics not readable: %+v %v", info, err)
			}
			item := m.List()[0]
			item.MinimumNodes, item.MaxResultAgeHours = 2, 1
			if mode == "family" {
				item.Family = "ipv4"
			}
			if mode == "duplicate" {
				results[1].IP = results[0].IP
			}
			if mode == "mixed-stale" {
				item.ProfileIDs = []string{"official", "relay"}
			}
			if _, err = m.Save(item, false); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			m.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
				if mode == "cancelled" {
					cancel()
					return context.Canceled
				}
				if mode == "expires-during-ws" {
					time.Sleep(600 * time.Millisecond)
				}
				return nil
			}
			failing = true
			attempt, err := m.Generate(ctx, c, "official")
			if err == nil || attempt.GenerationReport == nil {
				t.Fatalf("quality gate did not fail: %+v %v", attempt, err)
			}
			if mode == "cancelled" && (!errors.Is(err, context.Canceled) || attempt.GenerationReport.Diagnostics.Failures["cancelled"] == 0) {
				t.Fatalf("cancel missing from report: %+v %v", attempt.GenerationReport, err)
			}
			if mode == "family" && (attempt.GenerationReport.Filtered != 1 || attempt.GenerationReport.Nodes != 1) {
				t.Fatalf("filter counts incorrect: %+v", attempt.GenerationReport)
			}
			after, err := s.Read("subscriptions/official/"+published.CurrentRevision+".json", 8<<20)
			if err != nil || string(after) != string(before) || m.List()[0].CurrentRevision != published.CurrentRevision {
				t.Fatal("failed attempt changed current publication")
			}
			settings := m.Settings()
			if err = ValidateSettings(settings); err != nil {
				t.Fatal(err)
			}
			if settings[0].MinimumNodes != 2 || settings[0].MaxResultAgeHours != 1 || settings[0].GenerationReport != nil {
				t.Fatal("backup settings lost gates or include transient report")
			}
			if err = m.ReplaceSettings(settings, func(next []Subscription) error { return s.WriteJSON("state/subscriptions.json", next) }); err != nil {
				t.Fatal(err)
			}
			reloaded, err := Open(s, m.Results)
			if err != nil || reloaded.List()[0].MinimumNodes != 2 || reloaded.List()[0].MaxResultAgeHours != 1 {
				t.Fatalf("restored gates changed: %v", err)
			}
		})
	}
}

func TestSubscriptionQualityControlsFilterCandidates(t *testing.T) {
	speed := 12.5
	maxLoss := 5.0
	s := Subscription{QualityPolicy: "quality", IncludeRegions: []string{"North America"}, Ports: []int{443}, MinDownloadMiBps: 10, MaxLatencyMs: 80, MaxLossPercent: &maxLoss, MinCoveragePercent: 75, MaxDropPercent: 5}
	r := model.Result{Candidate: model.Candidate{Port: 443}, Region: "North America", TCPMeanMs: 40, SuccessCount: 3, Samples: []model.Sample{{}, {}, {}, {}}, LossPercent: 5, Download: &model.DownloadMeasurement{State: "passed", MiBps: speed}}
	if !qualityPasses(s, r) {
		t.Fatal("candidate meeting all quality controls was rejected")
	}
	r.Port = 8443
	if qualityPasses(s, r) {
		t.Fatal("candidate outside selected ports was retained")
	}
	r.Port, r.SuccessCount = 443, 2
	if qualityPasses(s, r) {
		t.Fatal("candidate below minimum coverage was retained")
	}
	r.SuccessCount, r.Download = 3, &model.DownloadMeasurement{State: "failed", MiBps: speed}
	if qualityPasses(s, r) {
		t.Fatal("candidate without a passed download was retained")
	}
}

func TestStrictQualityRequiresPassedDownload(t *testing.T) {
	s := Subscription{QualityPolicy: "strict"}
	r := model.Result{}
	if qualityPasses(s, r) {
		t.Fatal("strict policy accepted an untested download")
	}
	r.Download = &model.DownloadMeasurement{State: "passed", MiBps: 1}
	if !qualityPasses(s, r) {
		t.Fatal("strict policy rejected a passed download")
	}
}

func TestMinimumCoverageRejectsMissingMeasurementSamples(t *testing.T) {
	s := Subscription{MinCoveragePercent: 1}
	if qualityPasses(s, model.Result{SuccessCount: 0}) {
		t.Fatal("coverage threshold accepted a result with no measurement samples")
	}
}

func TestQualityPolicyChangesOrderingWithoutChangingQuantityDefault(t *testing.T) {
	lowLoss := model.Result{TCPMeanMs: 30, LossPercent: 0, Download: &model.DownloadMeasurement{State: "passed", MiBps: 1}}
	fast := model.Result{TCPMeanMs: 10, LossPercent: 5, Download: &model.DownloadMeasurement{State: "passed", MiBps: 20}}
	if !subscriptionLess(lowLoss, fast, "tcpMeanMs", false, "quality") {
		t.Fatal("quality policy did not prioritize success rate")
	}
	if !subscriptionLess(fast, lowLoss, "tcpMeanMs", false, "balanced") {
		t.Fatal("balanced policy did not retain latency priority")
	}
	if !subscriptionLess(fast, lowLoss, "tcpMeanMs", false, "quantity") {
		t.Fatal("quantity policy changed the legacy latency ordering")
	}
}
