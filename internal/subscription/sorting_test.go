package subscription

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestSnapshotSortMetricControlsSubscriptionLimitAndProvenance(t *testing.T) {
	for _, tc := range []struct{ metric, want string }{{"tcpMeanMs", "192.0.2.1"}, {"ttfbMeanMs", "192.0.2.2"}, {"totalMeanMs", "192.0.2.3"}} {
		t.Run(tc.metric, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			snapshot := model.Snapshot{RunID: "historical", ConfigRevision: 3, FinishedAt: time.Now().UTC(), SortMetric: tc.metric, Results: []model.Result{
				{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 5, TTFBMeanMs: 200, TotalMeanMs: 300},
				{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.2"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 20, TTFBMeanMs: 50, TotalMeanMs: 200},
				{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.3"), Port: 8443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 30, TTFBMeanMs: 100, TotalMeanMs: 150},
			}}
			m, err := Open(s, func(string, string) (model.Snapshot, error) { return snapshot, nil })
			if err != nil {
				t.Fatal(err)
			}
			item := m.List()[0]
			item.NodeLimit = 1
			item.NameTemplate = "{tcp}/{ttfb}/{total}/{latency}"
			item, err = m.Save(item, false)
			if err != nil {
				t.Fatal(err)
			}
			c := config.Default()
			c.Revision = 99
			c.Edgetunnel.Host, c.Edgetunnel.UUID = "worker.example.net", "12345678-1234-4234-8234-123456789abc"
			c.Optimization.VerifyWSBeforePublish = false
			// The current configuration must never override historical measurement ordering.
			c.Optimization.SortMetric = "totalMeanMs"
			published, err := m.Generate(context.Background(), c, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			var p Publication
			if err = s.ReadJSON("subscriptions/"+item.ID+"/"+published.CurrentRevision+".json", &p); err != nil {
				t.Fatal(err)
			}
			if len(p.Nodes) != 1 || p.Nodes[0].Address != tc.want || p.SortMetric != tc.metric || p.SubscriptionRevision != item.Revision || len(p.Sources) != 1 || p.Sources[0].RunID != snapshot.RunID || p.Sources[0].ConfigRevision != 3 || p.Sources[0].SortMetric != tc.metric {
				t.Fatalf("sorting/provenance: %+v", p)
			}
			nodes, _, err := m.Nodes(item.ID)
			if err != nil || nodes[0].SortMetric != tc.metric || nodes[0].SortValue == nil || strings.Contains(nodes[0].Name, "{") {
				t.Fatalf("node measurement metadata: %+v %v", nodes, err)
			}
		})
	}
}

func TestIndependentSubscriptionsSortOneSnapshot(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var rows []model.Result
	for i, speed := range []float64{0, 2, 16, 16, 0} {
		r := model.Result{Candidate: model.Candidate{IP: netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), Port: 443, Scheme: "https"}, TraceVerified: true,
			TCPMeanMs: float64(i + 1), TTFBMeanMs: float64(5 - i), TotalMeanMs: float64(10 - i)}
		if speed > 0 {
			r.Download = &model.DownloadMeasurement{State: "passed", MiBps: speed}
		}
		rows = append(rows, r)
	}
	snapshot := model.Snapshot{RunID: "same-snapshot", SortMetric: "tcpMeanMs", Results: rows}
	m, err := Open(s, func(profile, _ string) (model.Snapshot, error) {
		if profile != "official" {
			t.Fatal("unexpected source")
		}
		return snapshot, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Edgetunnel.Host, c.Edgetunnel.UUID = "worker.example.net", "fixture"
	c.Optimization.VerifyWSBeforePublish = false
	for _, tc := range []struct {
		metric string
		order  []int
	}{
		{"inherit", []int{2, 3, 4, 1, 5}},
		{"tcpMeanMs", []int{1, 2}},
		{"ttfbMeanMs", []int{5, 4}},
		{"totalMeanMs", []int{5, 4}},
		{"downloadMiBps", []int{3, 4, 2, 1, 5}},
	} {
		item := m.List()[0]
		item.ID, item.SortMetric = tc.metric, tc.metric
		item.NameTemplate, item.NodeLimit = "{index}#{download}#{latency}", len(tc.order)
		if _, err = m.Save(item, true); err != nil {
			t.Fatal(err)
		}
		if _, err = m.Generate(context.Background(), c, item.ID); err != nil {
			t.Fatal(err)
		}
		nodes, _, err := m.Nodes(item.ID)
		if err != nil || len(nodes) != len(tc.order) {
			t.Fatalf("%s: got %d nodes, %v", tc.metric, len(nodes), err)
		}
		for i, want := range tc.order {
			if nodes[i].Address != rows[want-1].IP.String() {
				t.Fatalf("%s wrong node at %d", tc.metric, i)
			}
		}
		if tc.metric == "downloadMiBps" {
			if nodes[0].SortMetric != tc.metric || nodes[0].SortValue != nil || nodes[0].DownloadMiBps == nil || *nodes[0].DownloadMiBps != 16 || nodes[0].Name != "1#16.00MiB/s#3.00ms" {
				t.Fatal("bandwidth measurement is missing or mislabeled as latency")
			}
			if nodes[3].DownloadMiBps != nil || nodes[3].SortValue != nil || nodes[3].Name != "4#未测速#1.00ms" {
				t.Fatal("untested backup acquired a false measurement")
			}
		}
	}
	if err := ValidateSettings(m.Settings()); err != nil {
		t.Fatal(err)
	}
	latency, _, err := m.Nodes("tcpMeanMs")
	if err != nil || len(latency) != 2 || latency[0].SortValue == nil || *latency[0].SortValue != 1 || latency[1].DownloadMiBps == nil || *latency[1].DownloadMiBps != 2 {
		t.Fatal("publishing another sort changed the latency subscription")
	}
	if rows[0].Download != nil || rows[1].Download == nil || rows[1].TCPMeanMs != 2 {
		t.Fatal("subscription sorting mutated the shared snapshot")
	}
}

func TestBandwidthUsesOnlyPassedMeasurements(t *testing.T) {
	failed := model.Result{Download: &model.DownloadMeasurement{State: "failed", MiBps: 100}, TCPMeanMs: 1}
	passed := model.Result{Download: &model.DownloadMeasurement{State: "passed", MiBps: 1}, TCPMeanMs: 10}
	if downloadSpeed(failed) != nil || !subscriptionLess(passed, failed, bandwidthMetric, false, "") {
		t.Fatal("failed measurements must not rank as valid bandwidth")
	}
	if !subscriptionLess(model.Result{TCPMeanMs: 1}, model.Result{TCPMeanMs: 5}, bandwidthMetric, false, "") {
		t.Fatal("legacy results without downloads must fall back to TCP latency")
	}
}

func TestMixedAndLegacyMetricsRequireExplicitChoiceAndPreservePublication(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	metrics := map[string]string{"official": "tcpMeanMs", "relay": "tcpMeanMs"}
	m, err := Open(s, func(profile, _ string) (model.Snapshot, error) {
		return model.Snapshot{RunID: profile + "-run", SortMetric: metrics[profile], Results: []model.Result{
			{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 10},
			{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 8443, Scheme: "https"}, TraceVerified: true, TCPMeanMs: 5},
			{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 80, Scheme: "http"}, TraceVerified: true, TCPMeanMs: 1},
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	item := m.List()[0]
	item.ProfileIDs = []string{"official", "relay"}
	item, err = m.Save(item, false)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Edgetunnel.Host, c.Edgetunnel.UUID = "worker.example.net", "12345678-1234-4234-8234-123456789abc"
	c.Optimization.VerifyWSBeforePublish = false
	first, err := m.Generate(context.Background(), c, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, metric := range []string{"ttfbMeanMs", ""} {
		metrics["relay"] = metric
		if _, err := m.Generate(context.Background(), c, item.ID); err == nil {
			t.Fatal("ambiguous historical metric accepted")
		}
		if current := m.List()[0]; current.CurrentRevision != first.CurrentRevision {
			t.Fatal("rejected publication changed current revision")
		}
	}
	item = m.List()[0]
	item.SortMetric = "tcpMeanMs"
	item, err = m.Save(item, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Generate(context.Background(), c, item.ID); err != nil {
		t.Fatal(err)
	}
	nodes, _, err := m.Nodes(item.ID)
	if err != nil || len(nodes) != 2 || nodes[0].Port != 80 || nodes[1].Port != 8443 {
		t.Fatalf("explicit legacy sorting/IP+scheme dedup: count=%d err=%v", len(nodes), err)
	}
	item = m.List()[0]
	item.Scheme = "https"
	if _, err = m.Save(item, false); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Generate(context.Background(), c, item.ID); err != nil {
		t.Fatal(err)
	}
	nodes, _, err = m.Nodes(item.ID)
	if err != nil || len(nodes) != 1 || nodes[0].Port != 8443 {
		t.Fatalf("scheme filter sorting: %+v %v", nodes, err)
	}
	settings := m.Settings()
	settings[0].SortMetric = ""
	if err := ValidateSettings(settings); err != nil {
		t.Fatalf("legacy settings backup rejected: %v", err)
	}
	if err := m.ReplaceSettings(settings, func([]Subscription) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if m.List()[0].SortMetric != "inherit" {
		t.Fatal("legacy settings did not default to inherit")
	}
}
