package optimizer

import (
	"context"
	"net/netip"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestQualityFilterBeforeDedupAndQuota(t *testing.T) {
	options := config.Default().Optimization
	candidates := []model.Candidate{
		{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"},
		{IP: netip.MustParseAddr("192.0.2.1"), Port: 8443, Scheme: "https"},
		{IP: netip.MustParseAddr("2001:db8::1"), Port: 443, Scheme: "https"},
	}
	results, err := Run(context.Background(), candidates, options, func(_ context.Context, c model.Candidate, _ config.Optimization) (model.Result, error) {
		colo, latency := "NRT", 12.0
		if c.Port == 8443 {
			colo, latency = "HKG", 20
		}
		if c.IP.Is6() {
			colo, latency = "HND", 25
		}
		return model.Result{Candidate: c, Colo: colo, TCPMeanMs: latency, TTFBMeanMs: latency * 2}, nil
	}, nil)
	if err != nil || len(results) != 3 {
		t.Fatalf("probe prematurely deduplicated ports: %+v %v", results, err)
	}
	profile := config.Profile{ExcludeRegions: []string{"日本东京"}}
	got := Rank(Filter(results, profile, options.SortMetric), options.SortMetric, 1, 1)
	if len(got) != 1 || got[0].Port != 8443 {
		t.Fatalf("eligible alternate port lost: %+v", got)
	}
	profile = config.Profile{IncludeRegions: []string{"nrt"}, MaxLatencyMs: 25}
	if got := Filter(results, profile, "tcpMeanMs"); len(got) != 2 {
		t.Fatalf("alias or inclusive threshold: %+v", got)
	}
	if got := Filter(results, profile, "ttfbMeanMs"); len(got) != 1 {
		t.Fatalf("threshold ignored sort metric: %+v", got)
	}
	results[0].Colo = "ZZZ"
	if got := Filter(results, config.Profile{IncludeRegions: []string{"未知地区"}}, "tcpMeanMs"); len(got) != 1 {
		t.Fatal("unknown region not selectable")
	}
}
